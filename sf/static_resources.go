package sf

import (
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
			data, err := os.ReadFile(content)
			if err != nil {
				return err
			}
			unzipped, err := lib.ExtractArchive(data, filepath.Join(directory, name), nil)
			if err != nil {
				return newError("SfError", "Could not expand the static resource %s: %s", name, err)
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
