package sf

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func resourceMetaOf(contentType string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<StaticResource xmlns="http://soap.sforce.com/2006/04/metadata">
    <cacheControl>Public</cacheControl>
    <contentType>` + contentType + `</contentType>
</StaticResource>
`
}

func resourceZip(t *testing.T, files map[string]string) string {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		entry.Write([]byte(content))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.String()
}

// resourceFiles describes the files in the staticresources directory under
// root, without the -meta.xml files.  A zip file is shown with its entries.
func resourceFiles(t *testing.T, root string) string {
	t.Helper()
	directory := filepath.Join(root, "staticresources")
	files, _ := regularFiles(directory)
	var described []string
	for _, file := range files {
		if isMetaFile(file) {
			continue
		}
		relative, _ := filepath.Rel(directory, file)
		described = append(described, filepath.ToSlash(relative)+"="+describeContent(t, readFile(t, file)))
	}
	return strings.Join(described, " ")
}

func describeContent(t *testing.T, content string) string {
	t.Helper()
	reader, err := zip.NewReader(strings.NewReader(content), int64(len(content)))
	if err != nil {
		return content
	}
	var entries []string
	for _, entry := range reader.File {
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(file)
		file.Close()
		entries = append(entries, entry.Name+":"+string(data))
	}
	sort.Strings(entries)
	return "zip(" + strings.Join(entries, ",") + ")"
}

func TestRetrieveUpdatesTheContentOfAStaticResource(t *testing.T) {
	const archive = "application/zip"
	const script = "application/javascript"
	orgZip := resourceZip(t, map[string]string{"a.js": "org", "img/b.txt": "org"})
	localZip := resourceZip(t, map[string]string{"a.js": "local"})
	tests := []struct {
		name        string
		contentType string
		local       map[string]string
		org         string
		want        string
		// deployed is the content a deploy sends after the retrieve.
		deployed string
	}{
		{"expanded", archive, map[string]string{"R/a.js": "local", "R/old.js": "local"}, orgZip, "R/a.js=org R/img/b.txt=org R/old.js=local", "zip(a.js:org,img/b.txt:org,old.js:local)"},
		{"expanded with a Name.resource file", archive, map[string]string{"R/a.js": "local", "R.resource": "stray"}, orgZip, "R/a.js=org R/img/b.txt=org R.resource=stray", "zip(a.js:org,img/b.txt:org)"},
		{"new archive", archive, nil, orgZip, "R/a.js=org R/img/b.txt=org", "zip(a.js:org,img/b.txt:org)"},
		{"archive stored as a zip file", archive, map[string]string{"R.zip": localZip}, orgZip, "R.zip=zip(a.js:org,img/b.txt:org)", "zip(a.js:org,img/b.txt:org)"},
		{"archive stored as Name.resource", archive, map[string]string{"R.resource": localZip}, orgZip, "R.resource=zip(a.js:org,img/b.txt:org)", "zip(a.js:org,img/b.txt:org)"},
		{"file with an extension", script, map[string]string{"R.js": "local"}, "org", "R.js=org", "org"},
		{"file with an extension and a Name.resource file", script, map[string]string{"R.js": "local", "R.resource": "stray"}, "org", "R.js=org R.resource=stray", "org"},
		{"file stored as Name.resource", script, map[string]string{"R.resource": "local"}, "org", "R.resource=org", "org"},
		{"new file", "text/css; charset=utf-8", nil, "org", "R.css=org", "org"},
		{"new file of an unknown type", "application/x-foo", nil, "org", "R.bin=org", "org"},
		{"archive type without an archive", archive, nil, "org", "R.zip=org", "org"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, fake, project := deploySetup(t)
			root := filepath.Join(project, "force-app", "main", "default")
			if tt.local != nil {
				local := map[string]string{"staticresources/R.resource-meta.xml": resourceMetaOf(tt.contentType)}
				for name, content := range tt.local {
					local["staticresources/"+name] = content
				}
				writeProjectFiles(t, project, local)
			}
			fake.retrieveZip = retrieveZip(t, map[string]string{
				"staticresources/R.resource":          tt.org,
				"staticresources/R.resource-meta.xml": resourceMetaOf(tt.contentType),
				"package.xml":                         "<Package/>",
			})
			if _, errOut, status := run("project", "retrieve", "start", "-m", "StaticResource:R"); status != 0 {
				t.Fatalf("retrieve: status %d, stderr %s", status, errOut)
			}
			got := strings.Split(resourceFiles(t, root), " ")
			want := strings.Split(tt.want, " ")
			sort.Strings(got)
			sort.Strings(want)
			if strings.Join(got, " ") != strings.Join(want, " ") {
				t.Errorf("files = %s, want %s", got, want)
			}
			if _, errOut, status := run("project", "deploy", "start", "-m", "StaticResource:R", "--json"); status != 0 {
				t.Fatalf("deploy: status %d, stderr %s", status, errOut)
			}
			if got := describeContent(t, fake.deployed["staticresources/R.resource"]); got != tt.deployed {
				t.Errorf("deployed = %s, want %s", got, tt.deployed)
			}
		})
	}
}

func TestRetrieveListsTheFilesOfAnExpandedStaticResource(t *testing.T) {
	_, fake, _ := deploySetup(t)
	fake.retrieveZip = retrieveZip(t, map[string]string{
		"staticresources/R.resource":          resourceZip(t, map[string]string{"a.js": "org", "img/b.txt": "org"}),
		"staticresources/R.resource-meta.xml": resourceMetaOf("application/zip"),
		"package.xml":                         "<Package/>",
	})
	out, errOut, status := run("project", "retrieve", "start", "-m", "StaticResource:R")
	if status != 0 {
		t.Fatalf("status %d, stderr %s", status, errOut)
	}
	position := -1
	for _, name := range []string{"R/a.js ", "R/img/b.txt ", "R.resource-meta.xml "} {
		next := strings.Index(out, "│ Created │ R    │ StaticResource │ force-app/main/default/staticresources/"+name)
		if next <= position {
			t.Errorf("%s is not listed after the files before it:\n%s", name, out)
		}
		position = next
	}
}

func TestRetrieveLeavesIgnoredFilesOfAStaticResource(t *testing.T) {
	remote := map[string]string{
		"staticresources/R.resource":          resourceZip(t, map[string]string{"a.js": "org", "b.js": "org"}),
		"staticresources/R.resource-meta.xml": resourceMetaOf("application/zip"),
		"package.xml":                         "<Package/>",
	}
	for _, tt := range []struct {
		pattern string
		local   bool
		want    string
		meta    bool
	}{
		{"**/R/a.js", true, "R/a.js=local R/b.js=org", true},
		{"**/R/a.js", false, "R/b.js=org", true},
		{"**/staticresources/R", true, "R/a.js=local", true},
		{"**/staticresources/R", false, "", false},
		{"**/R.resource-meta.xml", false, "", false},
	} {
		_, fake, project := deploySetup(t)
		root := filepath.Join(project, "force-app", "main", "default")
		if tt.local {
			writeProjectFiles(t, project, map[string]string{"staticresources/R/a.js": "local", "staticresources/R.resource-meta.xml": resourceMetaOf("application/zip")})
		}
		writeForceIgnore(t, project, tt.pattern)
		fake.retrieveZip = retrieveZip(t, remote)
		if _, errOut, status := run("project", "retrieve", "start", "-m", "StaticResource:R"); status != 0 {
			t.Fatalf("%s: status %d, stderr %s", tt.pattern, status, errOut)
		}
		if got := resourceFiles(t, root); got != tt.want {
			t.Errorf("%s: files = %s, want %s", tt.pattern, got, tt.want)
		}
		if got := isRegularFile(filepath.Join(root, "staticresources", "R.resource-meta.xml")); got != tt.meta {
			t.Errorf("%s: the project has the -meta.xml file: %v, want %v", tt.pattern, got, tt.meta)
		}
	}
}

func TestRetrieveDoesNotWriteOutsideAStaticResource(t *testing.T) {
	_, fake, project := deploySetup(t)
	root := filepath.Join(project, "force-app", "main", "default")
	meta := resourceMetaOf("application/zip")
	respond := func(entry string) {
		fake.retrieveZip = retrieveZip(t, map[string]string{
			"staticresources/R.resource":          resourceZip(t, map[string]string{entry: "org"}),
			"staticresources/R.resource-meta.xml": meta,
			"package.xml":                         "<Package/>",
		})
	}
	respond("../../classes/Greeter.cls")
	before := readFile(t, filepath.Join(root, "classes", "Greeter.cls"))
	if _, errOut, status := run("project", "retrieve", "start", "-m", "StaticResource:R"); status != 1 || !strings.Contains(errOut, "a path outside the resource") {
		t.Errorf("path outside the resource: status %d, stderr %q", status, errOut)
	}
	if got := readFile(t, filepath.Join(root, "classes", "Greeter.cls")); got != before {
		t.Errorf("Greeter = %q", got)
	}

	outside := t.TempDir()
	writeProjectFiles(t, project, map[string]string{"staticresources/R/a.js": "local", "staticresources/R.resource-meta.xml": meta})
	if err := os.Symlink(outside, filepath.Join(root, "staticresources", "R", "link")); err != nil {
		t.Skip(err)
	}
	respond("link/b.js")
	if _, errOut, status := run("project", "retrieve", "start", "-m", "StaticResource:R"); status != 1 || !strings.Contains(errOut, "is a symbolic link") {
		t.Errorf("symbolic link: status %d, stderr %q", status, errOut)
	}
	if files, _ := regularFiles(outside); len(files) != 0 {
		t.Errorf("files written through the link: %v", files)
	}
}

func TestConvertMdapiWritesStaticResourcesInSourceFormat(t *testing.T) {
	home := useTempHome(t)
	newSourceProject(t, home)
	mdapi := filepath.Join(home, "mdapi")
	for name, content := range map[string]string{
		"staticresources/Zip.resource":          resourceZip(t, map[string]string{"a.js": "a", "img/b.txt": "b"}),
		"staticresources/Zip.resource-meta.xml": resourceMetaOf("application/zip"),
		"staticresources/Js.resource":           "js",
		"staticresources/Js.resource-meta.xml":  resourceMetaOf("application/javascript"),
		"package.xml":                           `<Package xmlns="http://soap.sforce.com/2006/04/metadata"><types><members>*</members><name>StaticResource</name></types><version>62.0</version></Package>`,
	} {
		path := filepath.Join(mdapi, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(content), 0o644)
	}
	out, errOut, status := run("project", "convert", "mdapi", "-r", mdapi, "-d", "converted")
	if status != 0 {
		t.Fatalf("status %d, stderr %s", status, errOut)
	}
	if got, want := resourceFiles(t, filepath.Join("converted", "main", "default")), "Js.js=js Zip/a.js=a Zip/img/b.txt=b"; got != want {
		t.Errorf("files = %s, want %s", got, want)
	}
	if !strings.Contains(out, "staticresources/Zip ") || strings.Contains(out, "a.js") {
		t.Errorf("the expanded resource is not listed as one directory:\n%s", out)
	}
}
