package lib

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const staticResourceDirectory = "staticresources"

// sourceFormatStaticResource reports whether the file or directory at fpath,
// under root, belongs to a static resource stored in source (sfdx) format, and
// returns the resource's name and the path of its content. In metadata format
// a static resource is staticresources/Name.resource beside
// staticresources/Name.resource-meta.xml. Source format stores it in one of
// two other ways:
//
//   - A zip resource is expanded into the directory staticresources/Name.
//     The directory is used even when staticresources/Name.resource also
//     exists, as it does after force fetch --unpack, because the directory
//     holds the files that are edited.
//   - Any other resource keeps a file extension that matches its content type,
//     such as staticresources/Name.js, beside its -meta.xml file.
//
// fpath can be the -meta.xml file, the content file, the expanded directory,
// or any file or directory inside the expanded directory. find is
// StaticResourceContent or PreferredStaticResourceContent.
func sourceFormatStaticResource(root string, fpath string, find func(string, string) (string, bool)) (name string, content string, ok bool) {
	relativePath, err := filepath.Rel(root, fpath)
	if err != nil || !filepath.IsLocal(relativePath) {
		return "", "", false
	}
	parts := strings.Split(relativePath, string(os.PathSeparator))
	if len(parts) < 2 || parts[0] != staticResourceDirectory {
		return "", "", false
	}
	name = parts[1]
	if len(parts) == 2 {
		if info, err := os.Stat(fpath); err != nil || !info.IsDir() {
			// Static resource names cannot contain a period, so the
			// name of Name.resource-meta.xml or Name.js ends at the
			// first one.
			name, _, _ = strings.Cut(name, ".")
		}
	}
	if name == "" || strings.HasPrefix(name, ".") {
		return "", "", false
	}
	content, ok = find(filepath.Join(root, staticResourceDirectory), name)
	if !ok {
		return "", "", false
	}
	return name, content, true
}

// StaticResourceContent returns the path of the source-format content of the
// static resource name in typeDirectory: the expanded directory, or the single
// file named name with an extension other than .resource that sits beside
// name.resource-meta.xml. It reports false for a resource in metadata format
// or one whose content cannot be found.
func StaticResourceContent(typeDirectory string, name string) (string, bool) {
	expanded := filepath.Join(typeDirectory, name)
	if info, err := os.Stat(expanded); err == nil && info.IsDir() {
		return expanded, true
	}
	meta := name + ".resource-meta.xml"
	if _, err := os.Stat(filepath.Join(typeDirectory, meta)); err != nil {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(typeDirectory, name+".resource")); err == nil {
		return "", false
	}
	entries, err := os.ReadDir(typeDirectory)
	if err != nil {
		return "", false
	}
	content := ""
	for _, entry := range entries {
		if entry.Name() == meta || !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), name+".") {
			continue
		}
		if content != "" {
			// More than one file could be the content.
			return "", false
		}
		content = filepath.Join(typeDirectory, entry.Name())
	}
	return content, content != ""
}

// PreferredStaticResourceContent returns the path of the content that sf uses
// for the static resource name in typeDirectory. It differs from
// StaticResourceContent when there is more than one file: the one with the
// extension of the resource's content type is used, or else the first by name.
// That can be name.resource.
func PreferredStaticResourceContent(typeDirectory string, name string) (string, bool) {
	expanded := filepath.Join(typeDirectory, name)
	if info, err := os.Stat(expanded); err == nil && info.IsDir() {
		return expanded, true
	}
	meta := name + ".resource-meta.xml"
	metaData, err := os.ReadFile(filepath.Join(typeDirectory, meta))
	if err != nil {
		return "", false
	}
	entries, err := os.ReadDir(typeDirectory)
	if err != nil {
		return "", false
	}
	preferred := name + "." + StaticResourceExtension(StaticResourceContentType(metaData))
	content := ""
	for _, entry := range entries {
		if entry.Name() == meta || !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), name+".") {
			continue
		}
		if content == "" || entry.Name() == preferred {
			content = entry.Name()
		}
	}
	if content == "" {
		return "", false
	}
	return filepath.Join(typeDirectory, content), true
}

var staticResourceContentType = regexp.MustCompile(`<contentType>\s*([^<]*?)\s*</contentType>`)

// StaticResourceContentType returns the content type in the -meta.xml file of a
// static resource.
func StaticResourceContentType(meta []byte) string {
	if match := staticResourceContentType.FindSubmatch(meta); match != nil {
		return string(match[1])
	}
	return ""
}

// IsArchiveContentType reports whether sf expands a static resource of this
// content type into a directory.
func IsArchiveContentType(contentType string) bool {
	switch contentType {
	case "application/zip", "application/x-zip-compressed", "application/jar":
		return true
	}
	return false
}

// staticResourceExtensions holds the content types that sf has an extension
// for besides the ones in mimeTypeExtensions.
var staticResourceExtensions = map[string]string{
	"text/javascript":              "js",
	"application/x-javascript":     "js",
	"application/x-zip-compressed": "zip",
	"text/x-haml":                  "haml",
	"image/x-png":                  "png",
	"text/xml":                     "xml",
}

// StaticResourceExtension returns the file extension, without the period, that
// sf gives the content file of a static resource of this content type.
func StaticResourceExtension(contentType string) string {
	mimeType, _, _ := strings.Cut(contentType, ";")
	if extension, ok := mimeTypeExtensions[strings.ToLower(strings.TrimSpace(mimeType))]; ok {
		return extension
	}
	if extension, ok := staticResourceExtensions[contentType]; ok {
		return extension
	}
	return "bin"
}

// ExtractArchive extracts the files of a zip archive into directory, except the
// ones that skip, unless it is nil, reports true for. It reports false, and
// writes nothing, when data is not a zip archive or has no files. An entry whose
// path is outside the directory, or that a symbolic link in the directory would
// place elsewhere, is an error.
func ExtractArchive(data []byte, directory string, skip func(name string) bool) (bool, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if reader == nil {
		return false, nil
	}
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return false, nil
	}
	var entries []*zip.File
	for _, entry := range reader.File {
		if strings.HasSuffix(entry.Name, "/") || (skip != nil && skip(entry.Name)) {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(entry.Name)) {
			return false, fmt.Errorf("the archive for %s has a file with a path outside the resource: %s", directory, entry.Name)
		}
		entries = append(entries, entry)
	}
	for _, entry := range entries {
		if err := extractArchiveEntry(entry, directory); err != nil {
			return false, fmt.Errorf("could not extract %s into %s: %w", entry.Name, directory, err)
		}
	}
	return len(entries) > 0, nil
}

func extractArchiveEntry(entry *zip.File, directory string) error {
	path := directory
	for _, part := range strings.Split(filepath.Clean(filepath.FromSlash(entry.Name)), string(os.PathSeparator)) {
		path = filepath.Join(path, part)
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link", path)
		}
	}
	content, err := entry.Open()
	if err != nil {
		return err
	}
	defer content.Close()
	data, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644|entry.Mode().Perm()&0o111)
}

// skipMacOSEntry reports whether an entry of a static resource archive is one
// that force fetch does not extract, such as __MACOSX/._a.js.
func skipMacOSEntry(name string) bool {
	return strings.HasPrefix(name, "__")
}

// ExpandStaticResource extracts the archive of a static resource into the
// directory next to it that has the resource's name. The archive is
// name.resource, or a file such as name.zip. A directory that exists is left
// as it is, because StaticResourceEntryWriter has updated it.
func ExpandStaticResource(typeDirectory string, name string) error {
	directory := filepath.Join(typeDirectory, name)
	if info, err := os.Stat(directory); err == nil && info.IsDir() {
		return nil
	}
	content := directory + ".resource"
	if _, err := os.Stat(content); err != nil {
		found, ok := StaticResourceContent(typeDirectory, name)
		if !ok {
			return err
		}
		content = found
	}
	data, err := os.ReadFile(content)
	if err != nil {
		return err
	}
	extracted, err := ExtractArchive(data, directory, skipMacOSEntry)
	if err == nil && !extracted {
		err = fmt.Errorf("%s is not a zip archive with files", content)
	}
	return err
}

// StaticResourceEntryWriter returns a RetrieveEntryHandler that writes the
// content of a static resource to where the directory root already has it: the
// files of the expanded directory staticresources/Name, or a file such as
// staticresources/Name.js. staticresources/Name.resource is written when it
// exists or when root has no content of the resource. Files in an expanded
// directory that are not in the archive are kept. Other entries are passed to
// write.
func StaticResourceEntryWriter(root string, write RetrieveEntryHandler) RetrieveEntryHandler {
	return func(name string, r io.Reader) error {
		directory, file := path.Split(name)
		member, isContent := strings.CutSuffix(file, ".resource")
		if directory != staticResourceDirectory+"/" || !isContent {
			return write(name, r)
		}
		typeDirectory := filepath.Join(root, staticResourceDirectory)
		content, ok := PreferredStaticResourceContent(typeDirectory, member)
		if !ok || filepath.Ext(content) == ".resource" {
			return write(name, r)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		_, err = os.Stat(filepath.Join(typeDirectory, file))
		hasResourceFile := err == nil
		info, err := os.Stat(content)
		if err != nil {
			return err
		}
		updated := true
		if info.IsDir() {
			updated, err = ExtractArchive(data, content, skipMacOSEntry)
		} else if hasResourceFile && !hasContentTypeExtension(typeDirectory, member, content) {
			// The file can be unrelated to the resource.
			updated = false
		} else {
			err = os.WriteFile(content, data, 0o644)
		}
		if err != nil {
			return err
		}
		if hasResourceFile || !updated {
			return write(name, bytes.NewReader(data))
		}
		return nil
	}
}

// hasContentTypeExtension reports whether the content file of a static resource
// has the extension that sf gives the resource's content type.
func hasContentTypeExtension(typeDirectory, name, content string) bool {
	meta, err := os.ReadFile(filepath.Join(typeDirectory, name+".resource-meta.xml"))
	return err == nil && filepath.Ext(content) == "."+StaticResourceExtension(StaticResourceContentType(meta))
}

// addSourceFormatStaticResource adds the static resource that fpath belongs
// to when the resource is stored in source format, converting it to
// staticresources/Name.resource: an expanded directory is zipped, and a file
// such as Name.js is renamed. It reports false for a path that is not part of
// such a resource, which the caller then adds as it is.
func (pb *PackageBuilder) addSourceFormatStaticResource(fpath string) (bool, error) {
	find := StaticResourceContent
	if pb.PreferSourceContent {
		find = PreferredStaticResourceContent
	}
	name, content, ok := sourceFormatStaticResource(pb.Root, fpath, find)
	if !ok {
		return false, nil
	}
	pb.AddMetaToPackage("StaticResource", name)
	if !pb.IsPush {
		return true, nil
	}
	resourcePath := filepath.Join(staticResourceDirectory, name+".resource")
	if _, added := pb.Files[resourcePath]; added {
		return true, nil
	}

	var data []byte
	var err error
	if info, statErr := os.Stat(content); statErr == nil && info.IsDir() {
		data, err = zipDirectory(content)
	} else {
		data, err = os.ReadFile(content)
	}
	if err != nil {
		return true, fmt.Errorf("Could not add static resource %s: %w", name, err)
	}
	pb.Files[resourcePath] = data

	meta := filepath.Join(pb.Root, resourcePath+"-meta.xml")
	if metaData, err := os.ReadFile(meta); err == nil {
		pb.Files[resourcePath+"-meta.xml"] = metaData
	} else if !os.IsNotExist(err) {
		return true, fmt.Errorf("Could not add static resource %s: %w", name, err)
	}
	return true, nil
}

// zipDirectory returns a zip archive of the files under dir, named by their
// slash-separated paths relative to dir. Hidden files and directories, such
// as .DS_Store, are left out, as they are when a directory is pushed.
func zipDirectory(dir string) ([]byte, error) {
	buffer := new(bytes.Buffer)
	writer := zip.NewWriter(buffer)
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		relativePath, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relativePath)
		header.Method = zip.Deflate
		w, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}
