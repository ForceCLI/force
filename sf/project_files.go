package sf

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ForceCLI/force/lib"
)

// sfProject is the part of sfdx-project.json the project commands use.
type sfProject struct {
	Root               string
	PackageDirectories []struct {
		Path    string `json:"path"`
		Default bool   `json:"default"`
	} `json:"packageDirectories"`
	SourceApiVersion string `json:"sourceApiVersion"`
}

// loadProject reads sfdx-project.json from the working directory or one of
// its parents.
func loadProject() (*sfProject, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	root, ok := lib.SFProjectRoot(wd)
	if !ok {
		return nil, &Error{
			Name:     "InvalidProjectWorkspaceError",
			Message:  fmt.Sprintf("%s does not contain a valid Salesforce DX project.", wd),
			ExitCode: 1,
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "sfdx-project.json"))
	if err != nil {
		return nil, err
	}
	project := &sfProject{Root: root}
	if err := json.Unmarshal(data, project); err != nil {
		return nil, fmt.Errorf("sfdx-project.json: %w", err)
	}
	return project, nil
}

// defaultPackageDir returns the absolute path of the default package
// directory.
func (p *sfProject) defaultPackageDir() string {
	for _, dir := range p.PackageDirectories {
		if dir.Default {
			return filepath.Join(p.Root, dir.Path)
		}
	}
	if len(p.PackageDirectories) > 0 {
		return filepath.Join(p.Root, p.PackageDirectories[0].Path)
	}
	return filepath.Join(p.Root, "force-app")
}

func (p *sfProject) packageDirs() []string {
	dirs := make([]string, 0, len(p.PackageDirectories))
	for _, dir := range p.PackageDirectories {
		dirs = append(dirs, filepath.Join(p.Root, dir.Path))
	}
	return dirs
}

// metadataRoots returns the directories under path that hold metadata type
// directories such as classes or objects.  For force-app this is usually
// force-app/main/default.  When path is inside a metadata type directory,
// the root is the parent of that type directory.
func metadataRoots(path string) ([]string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// A path inside a type directory: walk up to the type directory.
	for dir := absolute; ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err == nil && info.IsDir() && lib.IsMetadataDirectory(filepath.Base(dir)) {
			return []string{filepath.Dir(dir)}, nil
		}
		if dir == filepath.Dir(dir) {
			break
		}
		if _, err := os.Stat(filepath.Join(dir, "sfdx-project.json")); err == nil {
			break
		}
	}
	var roots []string
	seen := map[string]bool{}
	err = filepath.Walk(absolute, func(walked string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		if lib.IsMetadataDirectory(info.Name()) && walked != absolute {
			root := filepath.Dir(walked)
			if !seen[root] {
				seen[root] = true
				roots = append(roots, root)
			}
			return filepath.SkipDir
		}
		return nil
	})
	return roots, err
}

// sourceSet is metadata gathered from local source, converted to metadata
// format.
type sourceSet struct {
	// files holds the metadata format files, keyed by path such as
	// classes/Greeter.cls.
	files lib.ForceMetadataFiles
	// types maps a metadata type to its member names.
	types map[string][]string
	// roots are the directories the files were read from.
	roots []string
	// ignore holds the .forceignore patterns of the project, or nil.
	ignore *forceIgnore
	// deletedPaths holds the files of the components a deploy deletes,
	// relative to the project, keyed by type and name ("ApexClass###A").
	deletedPaths map[string][]string
	// ignored holds the components named as Type:Name that addMetadata left
	// out because .forceignore covers them.
	ignored []string
	// allowMissing makes addMetadata list a component that has no files in
	// the manifest instead of returning an error.
	allowMissing bool
	// noFiles marks a set that stands for a deployment whose local files
	// are not known: sf then lists no files for it.
	noFiles bool
	// builders collect the components of each root while the set is made.
	builders []*rootBuilder
}

func newSourceSet() *sourceSet {
	return &sourceSet{files: lib.ForceMetadataFiles{}, types: map[string][]string{}}
}

func (s *sourceSet) merge(pb *lib.PackageBuilder) {
	for path, data := range pb.Files {
		if path != "package.xml" {
			s.files[path] = data
		}
	}
	for _, metaType := range pb.Metadata {
		for _, member := range metaType.Members {
			if !containsString(s.types[metaType.Name], member) {
				s.types[metaType.Name] = append(s.types[metaType.Name], member)
			}
		}
	}
	if !containsString(s.roots, pb.Root) {
		s.roots = append(s.roots, pb.Root)
	}
}

func containsString(values []string, value string) bool {
	for _, existing := range values {
		if existing == value {
			return true
		}
	}
	return false
}

// rootBuilder collects the components found under one metadata root.
type rootBuilder struct {
	lib.PackageBuilder
	// root is the directory the files come from.  The Root of the package
	// builder is root, or a copy of it without the files that .forceignore
	// leaves out.
	root string
	// cleanup deletes the copy.
	cleanup func()
	// used is set once components are added without an error.
	used bool
}

// builder returns the builder of the components under root.  A set has one
// builder per root, so that components of the same object, named separately,
// are composed into one file.
func (s *sourceSet) builder(root string) (*rootBuilder, error) {
	for _, existing := range s.builders {
		if existing.root == root {
			return existing, nil
		}
	}
	builder := &rootBuilder{PackageBuilder: lib.NewPushBuilder(), root: root, cleanup: func() {}}
	builder.Root = root
	builder.PreferSourceContent = true
	builder.DeferComposing()
	if s.ignore != nil {
		mirror, cleanup, err := s.ignore.mirrorWithoutIgnored(root)
		if err != nil {
			cleanup()
			return nil, err
		}
		builder.Root = mirror
		builder.cleanup = cleanup
	}
	s.builders = append(s.builders, builder)
	return builder, nil
}

// path translates a path under the root to the directory that the builder
// reads.
func (b *rootBuilder) path(path string) string {
	if b.Root == b.root {
		return path
	}
	relative, err := filepath.Rel(b.root, path)
	if err != nil {
		return path
	}
	return filepath.Join(b.Root, relative)
}

// newCollectedSourceSet returns a set of the components that add adds with
// addPath and addMetadata.
func newCollectedSourceSet(ignore *forceIgnore, add func(s *sourceSet) error) (*sourceSet, error) {
	s := newSourceSet()
	s.ignore = ignore
	defer func() {
		for _, builder := range s.builders {
			builder.cleanup()
		}
		s.builders = nil
	}()
	if err := add(s); err != nil {
		return nil, err
	}
	for _, builder := range s.builders {
		if !builder.used {
			continue
		}
		if err := builder.Compose(); err != nil {
			return nil, err
		}
		// Report the directory the files came from, not the copy.
		builder.Root = builder.root
		s.merge(&builder.PackageBuilder)
		if err := s.checkStaticResources(builder); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// checkStaticResources returns the error sf gives when .forceignore covers all
// the files of an expanded static resource in the set and not its -meta.xml
// file.
func (s *sourceSet) checkStaticResources(builder *rootBuilder) error {
	if s.ignore == nil {
		return nil
	}
	for file := range builder.Files {
		name, isMeta := strings.CutSuffix(filepath.Base(file), ".resource-meta.xml")
		if !isMeta || filepath.Base(filepath.Dir(file)) != "staticresources" {
			continue
		}
		if err := s.checkStaticResource(builder.root, name); err != nil {
			return err
		}
	}
	return nil
}

func (s *sourceSet) checkStaticResource(root, name string) error {
	directory := filepath.Join(root, "staticresources", name)
	meta := directory + ".resource-meta.xml"
	files, err := regularFiles(directory)
	if err == nil && len(files) > 0 && s.ignore.ignoresAll(files) && isRegularFile(meta) && !s.ignore.ignores(meta) {
		return newError("NoContentFoundError", "SourceComponent %s (metadata type = StaticResource) is missing its content file.", name)
	}
	return nil
}

// addPath adds the components under a source directory or file.
func (s *sourceSet) addPath(path string) error {
	if _, err := os.Stat(path); err != nil {
		return newError("SfError", "%s: File or folder not found", path)
	}
	roots, err := metadataRoots(path)
	if err != nil {
		return err
	}
	absolute, _ := filepath.Abs(path)
	if s.ignore != nil {
		if err := s.ignore.checkPath(absolute); err != nil {
			return err
		}
	}
	for _, root := range roots {
		builder, err := s.builder(root)
		if err != nil {
			return err
		}
		if err := builder.addUnder(absolute); err != nil {
			return err
		}
		builder.used = true
	}
	return nil
}

func (s *sourceSet) addPaths(paths []string) error {
	for _, path := range paths {
		if err := s.addPath(path); err != nil {
			return err
		}
	}
	return nil
}

// addUnder adds the components of the root that are under path, which is
// inside the root or holds it.
func (b *rootBuilder) addUnder(path string) error {
	if strings.HasPrefix(path, b.root+string(os.PathSeparator)) {
		// The path is a type directory, or a file or directory inside one.
		target := b.path(path)
		if _, err := os.Stat(target); err != nil {
			// Everything at the path is ignored.
			return nil
		}
		return b.Add(target)
	}
	entries, err := os.ReadDir(b.Root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() && lib.IsMetadataDirectory(entry.Name()) {
			if err := b.AddDirectory(filepath.Join(b.Root, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// addNamed adds the components named by a metadata type and a member, which
// is "*" for all of them, and reports whether there were any.
func addNamed(builder *lib.PackageBuilder, metadataType, member string) bool {
	added := builder.Added
	var err error
	if member == "*" {
		err = builder.AddMetadataType(metadataType)
	} else {
		err = builder.AddMetadataItem(metadataType, member)
	}
	return err == nil && builder.Added > added
}

// addMetadata adds components named as Type or Type:Name, found in the
// project's package directories.  A component named as Type:Name whose files
// are ignored is recorded in s.ignored.
func (s *sourceSet) addMetadata(project *sfProject, names []string) error {
	var roots []string
	for _, dir := range project.packageDirs() {
		found, err := metadataRoots(dir)
		if err != nil {
			continue
		}
		roots = append(roots, found...)
	}
	if s.ignore != nil {
		for _, root := range roots {
			if err := s.ignore.checkPath(root); err != nil {
				return err
			}
		}
	}
	for _, name := range names {
		metadataType, member, hasMember := strings.Cut(name, ":")
		if !hasMember {
			member = "*"
		}
		found := false
		for _, root := range roots {
			builder, err := s.builder(root)
			if err != nil {
				continue
			}
			if addNamed(&builder.PackageBuilder, metadataType, member) {
				builder.used = true
				found = true
			}
		}
		if found {
			continue
		}
		switch {
		case member != "*" && s.isIgnored(roots, metadataType, member):
			if metadataType == "StaticResource" {
				for _, root := range roots {
					if err := s.checkStaticResource(root, member); err != nil {
						return err
					}
				}
			}
			s.ignored = append(s.ignored, name)
		case s.allowMissing:
			if err := checkTypeName(metadataType); err != nil {
				return err
			}
			if !containsString(s.types[metadataType], member) {
				s.types[metadataType] = append(s.types[metadataType], member)
			}
		default:
			return newError("SfError", "No source-backed components present in the package for %s.", name)
		}
	}
	return nil
}

// isIgnored reports whether a component that is not in the set has files
// under one of the roots that .forceignore covers.
func (s *sourceSet) isIgnored(roots []string, metadataType, member string) bool {
	if s.ignore == nil {
		return false
	}
	for _, root := range roots {
		builder := lib.NewPushBuilder()
		builder.Root = root
		builder.DeferComposing()
		if addNamed(&builder, metadataType, member) {
			return true
		}
	}
	return false
}

// checkTypeName returns an error when sf has no metadata type of this name.
func checkTypeName(metadataType string) error {
	if lib.IsMetadataTypeName(metadataType) || registryKnowsType(metadataType) {
		return nil
	}
	return &Error{
		Name:     "RegistryError",
		Message:  fmt.Sprintf("Missing metadata type definition in registry for id '%s'.", metadataType),
		ExitCode: 1,
		Actions:  append(typeNameSuggestions(metadataType), registryTypeAdvice),
	}
}

type packageManifest struct {
	Types []struct {
		Members []string `xml:"members"`
		Name    string   `xml:"name"`
	} `xml:"types"`
	Version string `xml:"version"`
}

func readManifest(path string) (*packageManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	manifest := &packageManifest{}
	if err := xml.Unmarshal(data, manifest); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return manifest, nil
}

func (m *packageManifest) query() lib.ForceMetadataQuery {
	var query lib.ForceMetadataQuery
	for _, metaType := range m.Types {
		query = append(query, lib.ForceMetadataQueryElement{Name: []string{metaType.Name}, Members: metaType.Members})
	}
	return query
}

// metadataNames returns the manifest entries in the Type:Name form used by
// --metadata.
func (m *packageManifest) metadataNames() []string {
	var names []string
	for _, metaType := range m.Types {
		for _, member := range metaType.Members {
			if member == "*" {
				names = append(names, metaType.Name)
			} else {
				names = append(names, metaType.Name+":"+member)
			}
		}
	}
	return names
}

// packageXML writes a manifest in the layout sf writes: types sorted by
// name, members sorted, four-space indentation.
func packageXML(types map[string][]string, version string) []byte {
	names := make([]string, 0, len(types))
	for name := range types {
		names = append(names, name)
	}
	sort.Strings(names)
	var b bytes.Buffer
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<Package xmlns=\"http://soap.sforce.com/2006/04/metadata\">\n")
	for _, name := range names {
		members := append([]string{}, types[name]...)
		sort.Strings(members)
		b.WriteString("    <types>\n")
		for _, member := range members {
			b.WriteString("        <members>")
			xml.EscapeText(&b, []byte(member))
			b.WriteString("</members>\n")
		}
		fmt.Fprintf(&b, "        <name>%s</name>\n    </types>\n", name)
	}
	fmt.Fprintf(&b, "    <version>%s</version>\n</Package>\n", version)
	return b.Bytes()
}

// deployFiles returns the files to deploy, with a package.xml for the
// components in the set.
func (s *sourceSet) deployFiles(version string) lib.ForceMetadataFiles {
	files := lib.ForceMetadataFiles{}
	for path, data := range s.files {
		files[path] = data
	}
	files["package.xml"] = packageXML(s.types, version)
	return files
}

// localPaths returns the source files for a metadata format path such as
// classes/Greeter.cls or objects/Account.object: the file and its -meta.xml
// file, or the files of a source format component directory.
func (s *sourceSet) localPaths(metadataPath string) []string {
	var paths []string
	for _, root := range s.roots {
		base := filepath.Join(root, filepath.FromSlash(metadataPath))
		resourcePaths := staticResourceSourcePaths(metadataPath, root)
		for _, candidate := range []string{base, base + "-meta.xml"} {
			// The content of a static resource is in resourcePaths.
			if candidate == base && len(resourcePaths) > 0 {
				continue
			}
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				paths = append(paths, candidate)
			}
		}
		if folderPath, ok := lib.SourceFormatFolderPath(metadataPath); ok {
			candidate := filepath.Join(root, filepath.FromSlash(folderPath))
			if _, err := os.Stat(candidate); err == nil {
				paths = append(paths, candidate)
			}
		}
		paths = append(paths, resourcePaths...)
		if len(paths) > 0 {
			return paths
		}
		// A decomposed component: objects/Account.object is stored as
		// the directory objects/Account.
		directory := strings.TrimSuffix(base, filepath.Ext(base))
		if info, err := os.Stat(directory); err == nil && info.IsDir() {
			filepath.Walk(directory, func(path string, info os.FileInfo, err error) error {
				if err == nil && info.Mode().IsRegular() {
					paths = append(paths, path)
				}
				return nil
			})
			if len(paths) > 0 {
				return paths
			}
		}
	}
	return paths
}

// staticResourceSourcePaths returns the source format content files of the
// static resource at a metadata format path such as
// staticresources/Leaflet.resource: the files in the expanded directory
// staticresources/Leaflet, or a file such as staticresources/Leaflet.js or
// staticresources/Leaflet.resource.
func staticResourceSourcePaths(metadataPath string, root string) []string {
	directory, file := path.Split(metadataPath)
	if directory != "staticresources/" || path.Ext(file) != ".resource" {
		return nil
	}
	content, ok := lib.PreferredStaticResourceContent(filepath.Join(root, "staticresources"), strings.TrimSuffix(file, ".resource"))
	if !ok {
		return nil
	}
	info, err := os.Stat(content)
	if err != nil {
		return nil
	}
	if !info.IsDir() {
		return []string{content}
	}
	var paths []string
	filepath.WalkDir(content, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if file != content && strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			paths = append(paths, file)
		}
		return nil
	})
	return paths
}

// zipFiles builds a zip archive of metadata files, each under prefix.
func zipFiles(files lib.ForceMetadataFiles, prefix string) ([]byte, error) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry, err := writer.Create(prefix + filepath.ToSlash(name))
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// readMetadataDir reads a directory in metadata format, or a zip file of
// one, into deployable files.
func readMetadataDir(path string) (lib.ForceMetadataFiles, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, newError("SfError", "File or folder not found: %s", path)
	}
	files := lib.ForceMetadataFiles{}
	if !info.IsDir() {
		archive, err := zip.OpenReader(path)
		if err != nil {
			return nil, err
		}
		defer archive.Close()
		for _, entry := range archive.File {
			if entry.FileInfo().IsDir() {
				continue
			}
			reader, err := entry.Open()
			if err != nil {
				return nil, err
			}
			data, err := io.ReadAll(reader)
			reader.Close()
			if err != nil {
				return nil, err
			}
			files[entry.Name] = data
		}
		return files, nil
	}
	err = filepath.Walk(path, func(walked string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Name() == ".DS_Store" {
			return nil
		}
		relative, err := filepath.Rel(path, walked)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(walked)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(relative)] = data
		return nil
	})
	return files, err
}

// componentOfPath returns the metadata type and component name for a path
// relative to a metadata root, in either format.
func componentOfPath(relative string) (metadataType string, fullName string) {
	parts := strings.Split(filepath.ToSlash(relative), "/")
	metadataType, ok := lib.MetadataTypeForDirectory(parts[0])
	if !ok || len(parts) < 2 {
		return "", ""
	}
	name := strings.TrimSuffix(parts[1], "-meta.xml")
	if extension := filepath.Ext(name); extension != "" && len(parts) == 2 {
		name = strings.TrimSuffix(name, extension)
	}
	if len(parts) == 2 {
		return metadataType, name
	}
	// A file in a component directory: a bundle, a folder, or a
	// decomposed object.
	switch metadataType {
	case "CustomObject", "CustomObjectTranslation", "AuraDefinitionBundle", "LightningComponentBundle", "ExperienceBundle", "StaticResource":
		return metadataType, parts[1]
	}
	leaf := strings.TrimSuffix(parts[len(parts)-1], "-meta.xml")
	leaf = strings.TrimSuffix(leaf, filepath.Ext(leaf))
	return metadataType, strings.Join(append(parts[1:len(parts)-1], leaf), "/")
}
