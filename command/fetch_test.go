package command

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/ForceCLI/force/lib"
)

func TestFetchUnpacker_WritesEntriesAndCounts(t *testing.T) {
	root := t.TempDir()
	unpacker := newFetchUnpacker(root, EntryDiskWriter(root))

	entries := map[string]string{
		"classes/Foo.cls": "public class Foo {}",
		"pages/Bar.page":  "<apex:page/>",
		"package.xml":     "<Package/>",
	}
	for _, name := range []string{"classes/Foo.cls", "pages/Bar.page", "package.xml"} {
		if err := unpacker.handle(name, strings.NewReader(entries[name])); err != nil {
			t.Fatal(err)
		}
	}
	if unpacker.count != 2 {
		t.Errorf("count = %d, want 2 (package.xml does not count)", unpacker.count)
	}
	for name, content := range entries {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != content {
			t.Errorf("%s = %q, want %q", name, data, content)
		}
	}
}

func TestFetchUnpacker_PreservesExistingPackageXml(t *testing.T) {
	root := t.TempDir()
	existing := "<Package>mine</Package>"
	if err := os.WriteFile(filepath.Join(root, "package.xml"), []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}

	unpacker := newFetchUnpacker(root, EntryDiskWriter(root))
	if err := unpacker.handle("package.xml", strings.NewReader("<Package>server</Package>")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "package.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != existing {
		t.Errorf("existing package.xml was overwritten: %q", data)
	}
}

func buildResourceZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFetchUnpacker_ExpandsZipResources(t *testing.T) {
	oldUnpack := unpack
	unpack = true
	defer func() { unpack = oldUnpack }()

	root := t.TempDir()
	unpacker := newFetchUnpacker(root, EntryDiskWriter(root))

	resource := buildResourceZip(t, map[string]string{"js/app.js": "console.log(1)"})
	meta := `<?xml version="1.0" encoding="UTF-8"?>
<StaticResource xmlns="http://soap.sforce.com/2006/04/metadata">
    <cacheControl>Public</cacheControl>
    <contentType>application/zip</contentType>
</StaticResource>`

	if err := unpacker.handle("staticresources/app.resource", bytes.NewReader(resource)); err != nil {
		t.Fatal(err)
	}
	if err := unpacker.handle("staticresources/app.resource-meta.xml", strings.NewReader(meta)); err != nil {
		t.Fatal(err)
	}
	if len(unpacker.resourceMetas) != 1 {
		t.Fatalf("resourceMetas = %v, want the meta file recorded", unpacker.resourceMetas)
	}
	unpacker.expandResources()

	data, err := os.ReadFile(filepath.Join(root, "staticresources", "app", "js", "app.js"))
	if err != nil {
		t.Fatalf("expected expanded resource: %v", err)
	}
	if string(data) != "console.log(1)" {
		t.Errorf("expanded content = %q", data)
	}
}

func TestFetchUnpacker_DoesNotExpandNonZipResources(t *testing.T) {
	oldUnpack := unpack
	unpack = true
	defer func() { unpack = oldUnpack }()

	root := t.TempDir()
	unpacker := newFetchUnpacker(root, EntryDiskWriter(root))

	meta := `<?xml version="1.0" encoding="UTF-8"?>
<StaticResource xmlns="http://soap.sforce.com/2006/04/metadata">
    <contentType>image/png</contentType>
</StaticResource>`
	if err := unpacker.handle("staticresources/logo.resource", strings.NewReader("png-bytes")); err != nil {
		t.Fatal(err)
	}
	if err := unpacker.handle("staticresources/logo.resource-meta.xml", strings.NewReader(meta)); err != nil {
		t.Fatal(err)
	}
	unpacker.expandResources()

	if _, err := os.Stat(filepath.Join(root, "staticresources", "logo")); !os.IsNotExist(err) {
		t.Error("non-zip resource should not be expanded into a bundle folder")
	}
}

func TestFetchUnpacker_NoResourceCollectionWithoutUnpackFlag(t *testing.T) {
	oldUnpack := unpack
	unpack = false
	defer func() { unpack = oldUnpack }()

	root := t.TempDir()
	unpacker := newFetchUnpacker(root, EntryDiskWriter(root))
	meta := `<StaticResource><contentType>application/zip</contentType></StaticResource>`
	if err := unpacker.handle("staticresources/app.resource-meta.xml", strings.NewReader(meta)); err != nil {
		t.Fatal(err)
	}
	if len(unpacker.resourceMetas) != 0 {
		t.Errorf("resourceMetas = %v, want none without --unpack", unpacker.resourceMetas)
	}
}

func TestNotFoundMessage(t *testing.T) {
	const hint = "Does it exist in the org?"
	cases := []struct {
		name  string
		query ForceMetadataQuery
		want  string
	}{
		{
			name:  "named member",
			query: ForceMetadataQuery{{Name: []string{"ApexClass"}, Members: []string{"FooTest"}}},
			want:  "Could not find any objects for ApexClass FooTest. (Does it exist in the org?)",
		},
		{
			name: "several types",
			query: ForceMetadataQuery{
				{Name: []string{"ApexClass"}, Members: []string{"Foo", "Bar"}},
				{Name: []string{"Layout"}, Members: []string{"Account-Sales"}},
			},
			want: "Could not find any objects for ApexClass Foo, Bar; Layout Account-Sales. (Does it exist in the org?)",
		},
		{
			name:  "wildcard",
			query: ForceMetadataQuery{{Name: []string{"ApexClass"}, Members: []string{"*"}}},
			want:  "Could not find any objects for ApexClass. (Does it exist in the org?)",
		},
		{
			name:  "more members than are named",
			query: ForceMetadataQuery{{Name: []string{"ApexClass"}, Members: []string{"A", "B", "C", "D", "E", "F"}}},
			want:  "Could not find any objects for ApexClass (6 components). (Does it exist in the org?)",
		},
		{
			name:  "empty query",
			query: nil,
			want:  "Could not find any objects. (Does it exist in the org?)",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := notFoundMessage(c.query, hint); got != c.want {
				t.Errorf("notFoundMessage = %q, want %q", got, c.want)
			}
		})
	}
}

const retrievedCaseField = `<?xml version="1.0" encoding="UTF-8"?>
<CustomObject xmlns="http://soap.sforce.com/2006/04/metadata">
    <fields>
        <fullName>Last_Result__c</fullName>
        <externalId>false</externalId>
        <label>Last Result</label>
        <required>false</required>
        <type>Text</type>
        <length>255</length>
        <unique>false</unique>
    </fields>
</CustomObject>
`

func caseFieldQuery() ForceMetadataQuery {
	return ForceMetadataQuery{{Name: []string{"CustomField"}, Members: []string{"Case.Last_Result__c"}}}
}

func writeFetchTestFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// A field fetched by type into a source format directory is written as the
// field's own file, without a metadata format object file or a package.xml.
func TestFetchWriter_WritesSourceFormatIntoSourceFormatDirectory(t *testing.T) {
	root := t.TempDir()
	writeFetchTestFile(t, root, "objects/Case/Case.object-meta.xml", "existing object file")
	writeFetchTestFile(t, root, "objects/Case/fields/Status__c.field-meta.xml", "existing field file")
	write, err := fetchWriter(root, caseFieldQuery())
	if err != nil {
		t.Fatal(err)
	}
	unpacker := newFetchUnpacker(root, write)
	if err := unpacker.handle("objects/Case.object", strings.NewReader(retrievedCaseField)); err != nil {
		t.Fatal(err)
	}
	if err := unpacker.handle("package.xml", strings.NewReader("<Package/>")); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(root, "objects", "Case", "fields", "Last_Result__c.field-meta.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<CustomField") || !strings.Contains(string(data), "<fullName>Last_Result__c</fullName>") {
		t.Errorf("field file =\n%s", data)
	}
	for _, name := range []string{"objects/Case.object", "package.xml"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(name))); !os.IsNotExist(err) {
			t.Errorf("%s should not be written", name)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(root, "objects", "Case", "Case.object-meta.xml")); string(data) != "existing object file" {
		t.Errorf("object file was replaced: %q", data)
	}
}

// A field fetched into a metadata format directory is merged into the
// object's file.
func TestFetchWriter_MergesIntoMetadataFormatDirectory(t *testing.T) {
	root := t.TempDir()
	writeFetchTestFile(t, root, "objects/Case.object", `<?xml version="1.0" encoding="UTF-8"?>
<CustomObject xmlns="http://soap.sforce.com/2006/04/metadata">
    <enableFeeds>true</enableFeeds>
</CustomObject>
`)
	write, err := fetchWriter(root, caseFieldQuery())
	if err != nil {
		t.Fatal(err)
	}
	if err := write("objects/Case.object", strings.NewReader(retrievedCaseField)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "objects", "Case.object"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<enableFeeds>true</enableFeeds>") || !strings.Contains(string(data), "<fullName>Last_Result__c</fullName>") {
		t.Errorf("object file =\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(root, "objects", "Case")); !os.IsNotExist(err) {
		t.Error("source format directory should not be written")
	}
}

// A directory that does not exist yet gets metadata format files.
func TestFetchWriter_WritesMetadataFormatIntoNewDirectory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "new")
	write, err := fetchWriter(root, caseFieldQuery())
	if err != nil {
		t.Fatal(err)
	}
	if err := write("objects/Case.object", strings.NewReader(retrievedCaseField)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "objects", "Case.object")); err != nil {
		t.Error(err)
	}
}

func fetchResource(t *testing.T, root string, contentType string, content string) {
	t.Helper()
	write, err := fetchWriter(root, ForceMetadataQuery{{Name: []string{"StaticResource"}, Members: []string{"app"}}})
	if err != nil {
		t.Fatal(err)
	}
	unpacker := newFetchUnpacker(root, write)
	meta := "<StaticResource><contentType>" + contentType + "</contentType></StaticResource>"
	for _, entry := range [][2]string{{"staticresources/app.resource", content}, {"staticresources/app.resource-meta.xml", meta}} {
		if err := unpacker.handle(entry[0], strings.NewReader(entry[1])); err != nil {
			t.Fatal(err)
		}
	}
	unpacker.expandResources()
}

func TestFetchThenPushDeploysTheFetchedStaticResource(t *testing.T) {
	zipped := string(buildResourceZip(t, map[string]string{"js/app.js": "org"}))
	for name, tc := range map[string]struct {
		contentType string
		local       map[string]string
		content     string
		unpack      bool
		zipped      bool
	}{
		"directory":                    {"application/zip", map[string]string{"app/js/app.js": "local"}, zipped, false, true},
		"directory with --unpack":      {"application/zip", map[string]string{"app/js/app.js": "local"}, zipped, true, true},
		"directory and .resource file": {"application/zip", map[string]string{"app/js/app.js": "local", "app.resource": "local"}, zipped, false, true},
		"zip file":                     {"application/zip", map[string]string{"app.zip": "local"}, zipped, false, true},
		"zip file with --unpack":       {"application/zip", map[string]string{"app.zip": "local"}, zipped, true, true},
		"script":                       {"application/javascript", map[string]string{"app.js": "local"}, "org", false, false},
		"script and .resource file":    {"application/javascript", map[string]string{"app.js": "local", "app.resource": "local"}, "org", false, false},
		"new":                          {"application/zip", nil, zipped, false, true},
		"new with --unpack":            {"application/zip", nil, zipped, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			oldUnpack := unpack
			unpack = tc.unpack
			defer func() { unpack = oldUnpack }()
			// The name of a directory of the project can contain a period.
			root := filepath.Join(t.TempDir(), "my.project")
			if err := os.MkdirAll(root, 0o755); err != nil {
				t.Fatal(err)
			}
			for file, content := range tc.local {
				path := filepath.Join(root, "staticresources", filepath.FromSlash(file))
				os.MkdirAll(filepath.Dir(path), 0o755)
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
				os.WriteFile(filepath.Join(root, "staticresources", "app.resource-meta.xml"), []byte("<StaticResource><contentType>"+tc.contentType+"</contentType></StaticResource>"), 0o644)
			}
			fetchResource(t, root, tc.contentType, tc.content)

			pb := NewPushBuilder()
			pb.Root = root
			if err := pb.AddMetadataItem("StaticResource", "app"); err != nil {
				t.Fatal(err)
			}
			data := pb.Files[filepath.Join("staticresources", "app.resource")]
			got := string(data)
			if tc.zipped {
				reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
				if err != nil {
					t.Fatalf("pushed content is not a zip: %v", err)
				}
				file, err := reader.Open("js/app.js")
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				var content bytes.Buffer
				content.ReadFrom(file)
				got = content.String()
			}
			if got != "org" {
				t.Errorf("pushed content = %q, want the fetched content", got)
			}
			if tc.unpack {
				if content, _ := os.ReadFile(filepath.Join(root, "staticresources", "app", "js", "app.js")); string(content) != "org" {
					t.Errorf("unpacked file = %q", content)
				}
			}
			_, hadResourceFile := tc.local["app.resource"]
			_, err := os.Stat(filepath.Join(root, "staticresources", "app.resource"))
			if want := hadResourceFile || tc.local == nil; (err == nil) != want {
				t.Errorf("app.resource exists = %v, want %v", err == nil, want)
			}
		})
	}
}
