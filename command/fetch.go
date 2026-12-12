package command

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/ForceCLI/force/config"
	. "github.com/ForceCLI/force/error"
	. "github.com/ForceCLI/force/lib"
	"github.com/spf13/cobra"
)

func init() {
	fetchCmd.Flags().StringSliceVarP(&metadataName, "name", "n", []string{}, "names of metadata")
	fetchCmd.Flags().StringSliceVarP(&metadataTypes, "type", "t", []string{}, "Type of metadata to fetch")
	fetchCmd.Flags().StringVarP(&targetDirectory, "directory", "d", "", "Use to specify the root directory of your project")
	fetchCmd.Flags().BoolVarP(&unpack, "unpack", "u", false, "Unpack any static resources")
	fetchCmd.Flags().BoolVarP(&preserveZip, "preserve", "p", false, "keep zip file on disk")
	fetchCmd.Flags().StringP("xml", "x", "", "Package.xml file to use for fetch.")
	fetchCmd.MarkFlagsMutuallyExclusive("xml", "type")
	RootCmd.AddCommand(fetchCmd)
}

var fetchCmd = &cobra.Command{
	Use:   "fetch -t ApexClass",
	Short: "Export specified artifact(s) to a local directory",
	Long: `
Export specified artifact(s) to a local directory. Use "package" type to retrieve an unmanaged package.

Child components, such as a CustomField, are merged into an existing parent
file, such as objects/Opportunity.object, unless the parent component itself
is fetched.

When the directory the metadata is written to already holds source (sfdx)
format files, the retrieved metadata is written in source format: a fetched
CustomField Case.Status__c becomes objects/Case/fields/Status__c.field-meta.xml,
and no package.xml is written.

Paths to local files or directories can be passed instead of -t. The
retrieved metadata is written back in the format of those paths, so a source
(sfdx) format path updates the source format files.
`,
	Example: `
  force fetch -t=CustomObject -n=Book__c -n=Author__c
  force fetch -t Aura -n MyComponent -d /Users/me/Documents/Project/home
  force fetch -t AuraDefinitionBundle -t ApexClass
  force fetch -x myproj/metadata/package.xml
  force fetch force-app/main/default/objects/Account/fields/Email_ID__c.field-meta.xml
`,
	Run: func(cmd *cobra.Command, args []string) {
		SetPreserveZip(preserveZip)
		if len(args) > 0 {
			buildPackageAndFetch(args)
			return
		}
		if packageXml, _ := cmd.Flags().GetString("xml"); packageXml != "" {
			runFetchForPackageXml(packageXml)
			return
		}
		runFetch()
	},
}

type metaName = []string

var (
	metadataTypes   metaName
	targetDirectory string
	unpack          bool
	metadataName    metaName
	preserveZip     bool
)

func getWildcardQuery(force *Force, metadataTypes metaName) (query ForceMetadataQuery, err error) {
	var folders FolderedMetadata
	// For foldered metadata types, which don't support wildcards, get the list
	// of folders and all metadata within each folder.
	for _, metadataType := range metadataTypes {
		switch metadataType {
		case "EmailTemplate":
			fallthrough
		case "Dashboard":
			fallthrough
		case "Report":
			fallthrough
		case "Document":
			if folders == nil {
				folders, err = force.GetAllFolders()
			}
			if err != nil {
				ErrorAndExit(err.Error())
			}
			folderType := FolderType(metadataType)
			members, err := force.GetMetadataInFolders(folderType, folders[folderType])
			if err != nil {
				err = fmt.Errorf("Could not get metadata in folders: %s", err.Error())
				ErrorAndExit(err.Error())
			}
			query = append(query, ForceMetadataQueryElement{Name: []string{string(folderType)}, Members: members})
		default:
			mq := ForceMetadataQueryElement{
				Name:    []string{metadataType},
				Members: []string{"*"},
			}
			query = append(query, mq)
		}
	}
	return
}

func runFetchForPackageXml(packageXml string) {
	data, err := os.ReadFile(packageXml)
	if err != nil {
		ErrorAndExit(err.Error())
	}
	query, err := PackageXmlToQuery(data)
	if err != nil {
		ErrorAndExit(err.Error())
	}
	runFetchQuery(query)
}

// Fetch by Type
func runFetch() {
	if len(metadataTypes) == 0 {
		ErrorAndExit("must specify object type and/or object name or package xml path")
	}
	if len(metadataTypes) > 1 && len(metadataName) > 1 {
		ErrorAndExit("You cannot specify entity names if you specify more than one metadata type.")
	}

	if len(metadataTypes) == 1 && strings.ToLower(metadataTypes[0]) == "package" {
		root := fetchRoot()
		unpacker := newFetchUnpacker(root, EntryDiskWriter(root))
		unpacker.notFound = notFoundMessage(ForceMetadataQuery{{Name: []string{"package"}, Members: metadataName}}, "Is the package name correct?")
		var problems []string
		for names := range metadataName {
			packageProblems, err := force.Metadata.RetrievePackageStream(metadataName[names], unpacker.handle)
			if err != nil {
				ErrorAndExit(err.Error())
			}
			problems = append(problems, packageProblems...)
			if preserveZip {
				os.Rename("inbound.zip", fmt.Sprintf("%s.zip", metadataName[names]))
			}
		}
		unpacker.finish(problems)
		return
	}

	var query ForceMetadataQuery
	var err error
	if len(metadataName) > 0 {
		query = ForceMetadataQuery{
			{
				Name:    metadataTypes,
				Members: metadataName,
			},
		}
	} else {
		query, err = getWildcardQuery(force, metadataTypes)
		if err != nil {
			ErrorAndExit(err.Error())
		}
	}
	runFetchQuery(query)
}

func runFetchQuery(query ForceMetadataQuery) {
	root := fetchRoot()
	write, err := fetchWriter(root, query)
	if err != nil {
		ErrorAndExit(err.Error())
	}
	fetchQueryTo(root, query, write, "Is the metadata type correct?")
}

// fetchWriter returns the writer for metadata retrieved into root. A
// directory that holds source (sfdx) format files, as force import reads
// them, gets source format files. Any other directory, including one that
// does not exist yet, gets metadata format files.
func fetchWriter(root string, query ForceMetadataQuery) (RetrieveEntryHandler, error) {
	sourceFormat, err := HasSourceFormatFiles(root)
	if errors.Is(err, os.ErrNotExist) {
		return MergingEntryDiskWriter(root, query), nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read %s: %w", root, err)
	}
	if sourceFormat {
		return SourceFormatEntryWriter(root, query), nil
	}
	return MergingEntryDiskWriter(root, query), nil
}

func fetchQueryTo(root string, query ForceMetadataQuery, write RetrieveEntryHandler, hint string) {
	unpacker := newFetchUnpacker(root, write)
	unpacker.notFound = notFoundMessage(query, hint)
	problems, err := force.Metadata.RetrieveStream(query, unpacker.handle)
	if err != nil {
		ErrorAndExit(err.Error())
	}
	unpacker.finish(problems)
}

// maxNamedMembers is the most members of one metadata type that notFoundMessage
// names; a larger number is reported as a count.
const maxNamedMembers = 5

// notFoundMessage describes a retrieve that returned no files, naming the
// requested metadata types and members. Wildcard members are omitted.
func notFoundMessage(query ForceMetadataQuery, hint string) string {
	var requested []string
	for _, element := range query {
		description := strings.Join(element.Name, ", ")
		switch {
		case len(element.Members) == 0 || (len(element.Members) == 1 && element.Members[0] == "*"):
		case len(element.Members) > maxNamedMembers:
			description += fmt.Sprintf(" (%d components)", len(element.Members))
		default:
			description += " " + strings.Join(element.Members, ", ")
		}
		requested = append(requested, description)
	}
	if len(requested) == 0 {
		return "Could not find any objects. (" + hint + ")"
	}
	return "Could not find any objects for " + strings.Join(requested, "; ") + ". (" + hint + ")"
}

func fetchRoot() string {
	root := targetDirectory
	if root == "" {
		var err error
		root, err = config.GetSourceDir()
		if err != nil {
			fmt.Printf("Error obtaining root directory\n")
			ErrorAndExit(err.Error())
		}
	}
	return root
}

// fetchUnpacker writes retrieved entries to disk as they are streamed,
// preserving an existing package.xml and recording static resource metadata
// files for expansion after the retrieve completes.
type fetchUnpacker struct {
	root            string
	existingPackage bool
	write           RetrieveEntryHandler
	count           int
	resourceMetas   []string
	notFound        string
}

func newFetchUnpacker(root string, write RetrieveEntryHandler) *fetchUnpacker {
	existingPackage, _ := pathExists(filepath.Join(root, "package.xml"))
	return &fetchUnpacker{
		root:            root,
		existingPackage: existingPackage,
		write:           write,
	}
}

func (u *fetchUnpacker) handle(name string, r io.Reader) error {
	if name == "package.xml" {
		if u.existingPackage {
			return nil
		}
	} else {
		u.count++
	}
	if err := u.write(name, r); err != nil {
		return err
	}
	if unpack && strings.HasSuffix(name, ".resource-meta.xml") {
		u.resourceMetas = append(u.resourceMetas, name)
	}
	return nil
}

func (u *fetchUnpacker) finish(problems []string) {
	for _, problem := range problems {
		fmt.Fprintln(os.Stderr, problem)
	}
	if u.count == 0 {
		ErrorAndExit("%s", u.notFound)
	}
	u.expandResources()
	fmt.Printf("Exported to %s\n", u.root)
}

// expandResources expands static resources with a zip content type into a
// "bundle" folder
func (u *fetchUnpacker) expandResources() {
	if len(u.resourceMetas) == 0 {
		return
	}
	resourcesMap := make(map[string]string)
	for _, name := range u.resourceMetas {
		file := filepath.Join(u.root, filepath.FromSlash(name))
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var meta struct {
			CacheControl string `xml:"cacheControl"`
			ContentType  string `xml:"contentType"`
		}
		if err := xml.Unmarshal(data, &meta); err != nil {
			continue
		}
		if meta.ContentType == "application/zip" {
			resourceName := strings.TrimSuffix(filepath.Base(file), ".resource-meta.xml")
			resourcesMap[resourceName] = filepath.Join(filepath.Dir(file), resourceName+".resource")
		}
	}
	if len(resourcesMap) > 0 {
		unpackResources(resourcesMap)
	}
}

func pathExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func buildPackageAndFetch(paths []string) {
	// for each argument
	// add name and type to package
	pb := NewFetchBuilder()
	sourceDir := sourceDirFromPaths(paths)
	if sourceDir == "" {
		var err error
		sourceDir, err = config.GetSourceDir()
		if err != nil {
			ErrorAndExit("Could not find source dir")
		}
	}
	pb.Root = sourceDir
	for _, f := range paths {
		if info, err := os.Stat(f); err != nil {
			Log.Info("Cannot fetch", f, err.Error())
		} else if info.IsDir() {
			err := pb.AddDirectory(f)
			if err != nil {
				Log.Info("Could not add", f, err.Error())
			}
			Log.Info("Added", f)
		} else {
			err := pb.AddFile(f)
			if err != nil {
				Log.Info("Could not add", f, err.Error())
			} else {
				Log.Info("Fetching", f)
			}
		}
	}
	packageXml := pb.PackageXml()
	if len(pb.Metadata) == 0 {
		ErrorAndExit("Nothing to fetch")
	}

	query, err := PackageXmlToQuery(packageXml)
	if err != nil {
		ErrorAndExit(err.Error())
	}
	root := targetDirectory
	if root == "" {
		root = sourceDir
	}
	// Write the retrieved metadata back in the format of the paths it was
	// requested by.
	write := MergingEntryDiskWriter(root, query)
	if pb.SourceFormat {
		write = SourceFormatEntryWriter(root, query)
	}
	fetchQueryTo(root, query, pb.RestoreNestedPaths(write), "Does it exist in the org?")
}

func unpackResources(resourceMap map[string]string) {
	for _, value := range resourceMap {
		//resourcefile := filepath.Join(root, "staticresources", value)
		resourcefile := value
		dest := strings.Split(value, ".")[0]
		if err := os.MkdirAll(dest, 0755); err != nil {
			ErrorAndExit(err.Error())
		}
		r, err := zip.OpenReader(resourcefile)
		if err != nil {
			log.Fatal(err)
		}
		defer r.Close()
		for _, f := range r.File {
			rc, err := f.Open()
			if err != nil {
				fmt.Println(err)
			}
			defer rc.Close()

			path := dest
			if !strings.HasPrefix(f.Name, "__") {
				if f.FileInfo().IsDir() {
					path = filepath.Join(dest, f.Name)
					os.MkdirAll(path, f.Mode())
				} else {
					os.MkdirAll(filepath.Join(dest, filepath.Dir(f.Name)), 0777)
					zf, err := os.OpenFile(
						filepath.Join(dest, f.Name), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
					if err != nil {
						fmt.Println("OpenFile: ", err)
					}

					_, err = io.Copy(zf, rc)
					if err != nil {
						fmt.Println(err)
						zf.Close()
					}
					zf.Close()
				}
			}
		}
	}
}
