package sf

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ForceCLI/force/lib"
)

// stageStaticResources gives the static resources in a staging directory the
// source format of sf.  An archive is expanded into a directory named after the
// resource, and the content of any other resource gets the extension of its
// content type.  projectContent returns the path of the content that the
// project already has for a resource, or "".  An archive that the project
// stores as a file stays a file, and content that the project stores as
// Name.resource keeps that name.
func stageStaticResources(staging string, projectContent func(name string) string) error {
	directory := filepath.Join(staging, "staticresources")
	contents, err := filepath.Glob(filepath.Join(directory, "*.resource"))
	if err != nil {
		return err
	}
	for _, content := range contents {
		meta, err := os.ReadFile(content + "-meta.xml")
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(content), ".resource")
		contentType := lib.StaticResourceContentType(meta)
		existing := projectContent(name)
		expanded := false
		if info, err := os.Stat(existing); err == nil {
			expanded = info.IsDir()
		}
		if lib.IsArchiveContentType(contentType) && (existing == "" || expanded) {
			unzipped, err := expandArchive(content, filepath.Join(directory, name))
			if err != nil {
				return err
			}
			if unzipped {
				if err := os.Remove(content); err != nil {
					return err
				}
				continue
			}
		}
		if !expanded && filepath.Ext(existing) == ".resource" {
			continue
		}
		if err := os.Rename(content, filepath.Join(directory, name+"."+lib.StaticResourceExtension(contentType))); err != nil {
			return err
		}
	}
	return nil
}

// expandArchive extracts the files of the zip archive at path into directory.
// It returns false, and writes nothing, when the file is not a zip archive or
// is an empty one.
func expandArchive(path, directory string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil && reader == nil {
		return false, nil
	}
	var entries []*zip.File
	for _, entry := range reader.File {
		if strings.HasSuffix(entry.Name, "/") {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(entry.Name)) {
			return false, newError("SfError", "The static resource %s has a file with a path outside the resource: %s", filepath.Base(directory), entry.Name)
		}
		entries = append(entries, entry)
	}
	for _, entry := range entries {
		if err := extractEntry(entry, filepath.Join(directory, filepath.FromSlash(entry.Name))); err != nil {
			return false, newError("SfError", "Could not extract %s from the static resource %s: %s", entry.Name, filepath.Base(directory), err)
		}
	}
	return len(entries) > 0, nil
}

func extractEntry(entry *zip.File, target string) error {
	content, err := entry.Open()
	if err != nil {
		return err
	}
	defer content.Close()
	data, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o644)
}

// checkExpandedTarget returns an error when a symbolic link in the directory
// of an expanded static resource would make a write to target change a file
// elsewhere.  relative is the path of target from the directory that holds
// staticresources.
func checkExpandedTarget(target, relative string) error {
	parts := strings.Split(filepath.ToSlash(relative), "/")
	if parts[0] != "staticresources" || len(parts) < 3 {
		return nil
	}
	path := target
	for range parts[2:] {
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return newError("SfError", "Did not write %s because %s is a symbolic link.", target, path)
		}
		path = filepath.Dir(path)
	}
	return nil
}

// withoutContent returns the -meta.xml files among the targets of a static
// resource whose content files are all ignored, when the project does not have
// the resource yet.  The -meta.xml file alone could not be deployed.
func (f *forceIgnore) withoutContent(targets []string) map[string]bool {
	written := map[string]bool{}
	for _, target := range targets {
		if !isMetaFile(target) && !f.ignores(target) {
			written[f.metaFileOf(target)] = true
		}
	}
	alone := map[string]bool{}
	for _, target := range targets {
		_, parts := f.splitAtTypeDirectory(target)
		if len(parts) == 2 && parts[0] == "staticresources" && isMetaFile(target) && !written[target] && !isRegularFile(target) {
			alone[target] = true
		}
	}
	return alone
}

// collapseExpandedResources replaces the files of each expanded static
// resource with one entry for its directory, which is what sf lists when it
// converts metadata.
func collapseExpandedResources(results []fileResult) []fileResult {
	collapsed := make([]fileResult, 0, len(results))
	index := map[string]int{}
	for _, result := range results {
		if result.Type == "StaticResource" {
			directory := "staticresources/" + result.FullName
			if at := strings.Index(filepath.ToSlash(result.FilePath), directory+"/"); at >= 0 {
				result.FilePath = result.FilePath[:at+len(directory)]
				if i, seen := index[result.FilePath]; seen {
					if collapsed[i].State != result.State {
						collapsed[i].State = "Changed"
					}
					continue
				}
				index[result.FilePath] = len(collapsed)
			}
		}
		collapsed = append(collapsed, result)
	}
	return collapsed
}
