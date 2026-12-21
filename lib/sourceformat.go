package lib

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ForceCLI/force-md/metadata"
	"github.com/ForceCLI/force-md/metadata/objectTranslations"
	"github.com/ForceCLI/force-md/metadata/objects"
)

// folderSuffixes maps the directory of a foldered metadata type to the
// suffix source format gives its folder files: a report folder that is
// reports/Sales-meta.xml in metadata format is
// reports/Sales.reportFolder-meta.xml in source format.
var folderSuffixes = map[string]string{
	"dashboards": ".dashboardFolder",
	"documents":  ".documentFolder",
	"email":      ".emailFolder",
	"reports":    ".reportFolder",
}

// SourceFormatFolderPath returns the source format path of a folder file, given
// its slash-separated metadata format path: reports/Sales/East-meta.xml, the
// file of a folder in the folder Sales, is
// reports/Sales/East.reportFolder-meta.xml. It reports false for any other
// path.
func SourceFormatFolderPath(metadataPath string) (string, bool) {
	typeDirectory, _, _ := strings.Cut(metadataPath, "/")
	folderSuffix, hasFolders := folderSuffixes[typeDirectory]
	folder, isMeta := strings.CutSuffix(metadataPath, "-meta.xml")
	// A folder name has no period. The -meta.xml file of a document or an
	// email template has the extension of its content.
	if !hasFolders || !isMeta || strings.Contains(path.Base(folder), ".") {
		return "", false
	}
	return folder + folderSuffix + "-meta.xml", true
}

// isSourceFormatFolderFile reports whether a path, relative to the metadata
// root and split into parts, is the file of a folder in source format, such as
// reports/Sales/East.reportFolder-meta.xml.
func isSourceFormatFolderFile(mp metapath, parts []string) bool {
	if !mp.hasFolder || mp.onlyFolder {
		return false
	}
	return len(parts) == 2 || strings.HasSuffix(parts[len(parts)-1], folderSuffixes[mp.path]+"-meta.xml")
}

// SourceFormatEntryWriter returns a RetrieveEntryHandler that converts each
// retrieved metadata format entry to source (sfdx) format and writes it under
// root. Objects and object translations are split into a file per child
// component. The object's own objects/<Object>/<Object>.object-meta.xml file
// is only written when query requests the CustomObject, so retrieving a
// CustomField writes only the field's file. package.xml is not written.
func SourceFormatEntryWriter(root string, query ForceMetadataQuery) RetrieveEntryHandler {
	write := EntryDiskWriter(root)
	requested := newRequestedComponents(query)
	return func(name string, r io.Reader) error {
		if name == "package.xml" {
			_, err := io.Copy(io.Discard, r)
			return err
		}
		parts := strings.Split(name, "/")
		mp, ok := metapathForDirectory(parts[0])
		folderPath, isFolder := SourceFormatFolderPath(name)
		switch {
		case !ok:
			return write(name, r)
		case len(parts) == 2 && (mp.name == "CustomObject" || mp.name == "CustomObjectTranslation"):
			return writeDecomposed(write, mp.name, name, r, requested)
		case isFolder:
			return write(folderPath, r)
		case mp.contentFile || mp.onlyFolder || strings.HasSuffix(name, "-meta.xml"):
			return write(name, r)
		default:
			return write(name+"-meta.xml", r)
		}
	}
}

// writeDecomposed splits a metadata format object or object translation into
// its source format files and writes them.
func writeDecomposed(write RetrieveEntryHandler, typeName string, name string, r io.Reader, requested requestedComponents) error {
	// force-md takes the component's name from its file name, so parse a
	// copy stored under the same name.
	tmpDir, err := os.MkdirTemp("", "force-fetch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	if err := EntryDiskWriter(tmpDir)(name, r); err != nil {
		return err
	}
	tmpPath := filepath.Join(tmpDir, filepath.FromSlash(name))

	var generator metadata.FilesGenerator
	if typeName == "CustomObject" {
		generator, err = objects.Open(tmpPath)
	} else {
		generator, err = objectTranslations.Open(tmpPath)
	}
	if err != nil {
		return fmt.Errorf("could not read retrieved %s: %w", name, err)
	}
	files, err := generator.Files(metadata.SourceFormat)
	if err != nil {
		return fmt.Errorf("could not convert retrieved %s to source format: %w", name, err)
	}

	member := strings.TrimSuffix(filepath.Base(tmpPath), filepath.Ext(tmpPath))
	objectFile := "objects/" + member + "/" + member + ".object-meta.xml"
	for path, content := range files {
		path = filepath.ToSlash(path)
		if typeName == "CustomObject" && path == objectFile && !requested.has(typeName, member) {
			continue
		}
		if err := write(path, bytes.NewReader(content)); err != nil {
			return err
		}
	}
	return nil
}
