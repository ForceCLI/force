package sf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeProjectFiles writes files under the main/default directory of the
// project.
func writeProjectFiles(t *testing.T, project string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(project, "force-app", "main", "default", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func writeForceIgnore(t *testing.T, project string, patterns ...string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(project, ".forceignore"), []byte(strings.Join(patterns, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	bundleMeta   = `<LightningComponentBundle xmlns="http://soap.sforce.com/2006/04/metadata"><apiVersion>62.0</apiVersion></LightningComponentBundle>`
	resourceMeta = `<StaticResource xmlns="http://soap.sforce.com/2006/04/metadata"><contentType>application/javascript</contentType></StaticResource>`
	archiveMeta  = `<StaticResource xmlns="http://soap.sforce.com/2006/04/metadata"><contentType>application/zip</contentType></StaticResource>`
	packageMeta  = `<InstalledPackage xmlns="http://soap.sforce.com/2006/04/metadata"><versionNumber>1.0</versionNumber></InstalledPackage>`
)

// The expected results are those of sf 2.127.2 for the same files.
func TestConvertSourceAppliesForceIgnoreAsSfDoes(t *testing.T) {
	const greeter = "classes/Greeter.cls classes/Greeter.cls-meta.xml"
	tests := []struct {
		name    string
		pattern string
		args    []string
		files   string
		members []string
		err     string
	}{
		{"an ignored component", "**/Greeter.cls*", []string{"-m", "ApexClass:Greeter"}, "", nil, ""},
		{"an ignored component and another", "**/GreeterTest.cls*", []string{"-m", "ApexClass:GreeterTest", "-m", "ApexClass:Greeter"}, greeter, []string{"Greeter"}, ""},
		{"a component without files", "", []string{"-m", "ApexClass:Missing"}, "", []string{"Missing"}, ""},
		{"a component without files and another", "", []string{"-m", "ApexClass:Missing", "-m", "ApexClass:Greeter"}, greeter, []string{"Greeter", "Missing"}, ""},
		{"a type without files", "", []string{"-m", "Layout"}, "", []string{"*"}, ""},
		{"a type that does not exist", "", []string{"-m", "Bogus"}, "", nil, "Error (RegistryError): Missing metadata type definition in registry for id 'Bogus'."},
		{"a path to an ignored file", "**/Greeter.cls*", []string{"-p", "force-app/main/default/classes/Greeter.cls"}, "", nil, ""},
		{"a directory of ignored files", "*.cls*", []string{"-p", "force-app/main/default/classes"}, "", nil, ""},
		{"an ignored component with a root directory", "**/Greeter.cls*", []string{"-r", "force-app/main/default/lwc", "-m", "ApexClass:Greeter"}, "", nil, ""},
		{"a class without its -meta.xml file in the pattern", "**/Greeter.cls", []string{"-p", "force-app"}, "", nil, "Error (NoSourceIgnoreError): ApexClass metadata types require source files, but "},
		{"another class than the one named", "**/Greeter.cls", []string{"-m", "ApexClass:GreeterTest"}, "", nil, "Error (NoSourceIgnoreError): "},
		{"the -meta.xml file of a class", "**/GreeterTest.cls-meta.xml", []string{"-p", "force-app/main/default/classes"}, greeter, []string{"Greeter"}, ""},
		{"the -meta.xml file of the class at the path", "**/Greeter.cls-meta.xml", []string{"-p", "force-app/main/default/classes/Greeter.cls"}, "", nil, "Error (UnexpectedForceIgnore): Metadata xml file "},
		{"one file of a bundle", "**/lwc/card/card.js", []string{"-m", "LightningComponentBundle:card"}, "lwc/card/card.html lwc/card/card.js-meta.xml", []string{"card"}, ""},
		{"a bundle directory", "**/lwc/card", []string{"-p", "force-app/main/default/lwc"}, "", nil, ""},
		{"the -meta.xml file of a bundle", "**/card.js-meta.xml", []string{"-p", "force-app/main/default/lwc"}, "", nil, "Error (UnexpectedForceIgnore): Metadata xml file "},
		{"the content of a static resource", "**/Lib.js", []string{"-m", "StaticResource:Lib"}, "staticresources/Lib.resource staticresources/Lib.resource-meta.xml", []string{"Lib"}, ""},
		{"the -meta.xml file of a static resource", "**/Lib.resource-meta.xml", []string{"-m", "StaticResource:Lib"}, "", nil, ""},
		{"all the files of an expanded static resource", "**/staticresources/Zip/**", []string{"-m", "StaticResource:Zip"}, "", nil, "Error (NoContentFoundError): SourceComponent Zip (metadata type = StaticResource) is missing its content file."},
		{"all the files of an expanded static resource in the directory", "**/staticresources/Zip", []string{"-p", "force-app/main/default/staticresources"}, "", nil, "Error (NoContentFoundError): "},
		{"all the files of an expanded static resource of the type", "**/staticresources/Zip", []string{"-m", "StaticResource"}, "", nil, "Error (NoContentFoundError): "},
		{"all the files of an expanded static resource that is not named", "**/staticresources/Zip", []string{"-m", "ApexClass:Greeter"}, greeter, []string{"Greeter"}, ""},
		{"a pattern without -meta.xml", "*.installedPackage", []string{"-p", "force-app/main/default/installedPackages"}, "installedPackages/Pkg.installedPackage", []string{"Pkg"}, ""},
		{"a pattern with -meta.xml", "*.installedPackage-meta.xml", []string{"-p", "force-app/main/default/installedPackages"}, "", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := useTempHome(t)
			project := newSourceProject(t, home)
			writeProjectFiles(t, project, map[string]string{
				"lwc/card/card.js":                                "export default class Card {}",
				"lwc/card/card.html":                              "<template></template>",
				"lwc/card/card.js-meta.xml":                       bundleMeta,
				"staticresources/Lib.js":                          "// lib",
				"staticresources/Lib.resource-meta.xml":           resourceMeta,
				"staticresources/Zip/a.js":                        "// a",
				"staticresources/Zip.resource-meta.xml":           archiveMeta,
				"installedPackages/Pkg.installedPackage-meta.xml": packageMeta,
			})
			writeForceIgnore(t, project, tt.pattern)
			out := filepath.Join(home, "out")
			_, errOut, status := run(append([]string{"project", "convert", "source", "-d", out}, tt.args...)...)
			if tt.err != "" {
				if status != 1 || !strings.HasPrefix(errOut, tt.err) {
					t.Errorf("status %d, stderr %q, want %q", status, errOut, tt.err)
				}
				return
			}
			if status != 0 {
				t.Fatalf("status %d, stderr %s", status, errOut)
			}
			if got := strings.Join(convertedFiles(out), " "); got != tt.files {
				t.Errorf("files = %s, want %s", got, tt.files)
			}
			manifest, err := readManifest(filepath.Join(out, "package.xml"))
			if err != nil {
				t.Fatal(err)
			}
			var members []string
			for _, metaType := range manifest.Types {
				members = append(members, metaType.Members...)
			}
			if strings.Join(members, " ") != strings.Join(tt.members, " ") {
				t.Errorf("members = %v, want %v", members, tt.members)
			}
		})
	}
}

func TestDeployOfAnIgnoredComponentHasNothingToDeploy(t *testing.T) {
	_, fake, project := deploySetup(t)
	writeForceIgnore(t, project, "**/GreeterTest.cls*")
	_, errOut, status := run("project", "deploy", "start", "-m", "ApexClass:GreeterTest")
	if status != 1 || !strings.HasPrefix(errOut, "Error (NothingToDeploy): No local changes to deploy.") {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
	if _, errOut, status := run("project", "deploy", "start", "-m", "ApexClass:GreeterTest", "-m", "ApexClass:Greeter", "--json"); status != 0 {
		t.Fatalf("status %d, stderr %s", status, errOut)
	}
	if _, ok := fake.deployed["classes/Greeter.cls"]; !ok || strings.Contains(fake.deployed["package.xml"], "GreeterTest") {
		t.Errorf("deployed = %v", keys(fake.deployed))
	}
}

func TestDeleteSourceRefusesIgnoredComponents(t *testing.T) {
	_, fake, project := deploySetup(t)
	class := filepath.Join(project, "force-app", "main", "default", "classes", "GreeterTest.cls")
	for _, tt := range []struct {
		pattern string
		args    []string
		err     string
	}{
		{"**/GreeterTest.cls*", []string{"-m", "ApexClass:GreeterTest"}, "Error (ComponentSetError): No source-backed components present in the package."},
		{"**/GreeterTest.cls*", []string{"-p", class}, "Error (ComponentSetError): No source-backed components present in the package."},
		{"**/GreeterTest.cls", []string{"-m", "ApexClass:GreeterTest"}, "Error (NoSourceIgnoreError): "},
	} {
		writeForceIgnore(t, project, tt.pattern)
		_, errOut, status := run(append([]string{"project", "delete", "source", "--no-prompt"}, tt.args...)...)
		if status != 1 || !strings.HasPrefix(errOut, tt.err) {
			t.Errorf("%s %v: status %d, stderr %q", tt.pattern, tt.args, status, errOut)
		}
		if len(fake.deployed) != 0 {
			t.Errorf("%s %v: the org was asked to delete %v", tt.pattern, tt.args, fake.deployed)
		}
		if _, err := os.Stat(class); err != nil {
			t.Errorf("%s %v: %v", tt.pattern, tt.args, err)
		}
	}
}

func TestRetrieveDoesNotWriteIgnoredFiles(t *testing.T) {
	remote := map[string]string{
		"classes/Greeter.cls":              "public class Greeter { /* org */ }",
		"classes/Greeter.cls-meta.xml":     greeterMeta,
		"classes/GreeterTest.cls":          "public class GreeterTest { /* org */ }",
		"classes/GreeterTest.cls-meta.xml": greeterMeta,
		"classes/Remote.cls":               "public class Remote { /* org */ }",
		"classes/Remote.cls-meta.xml":      greeterMeta,
		"package.xml":                      "<Package/>",
	}
	const directory = "force-app/main/default/classes/"
	tests := []struct {
		name     string
		patterns []string
		args     []string
		written  string
		err      string
	}{
		{"by type", []string{"**/GreeterTest.cls*", "**/Remote.cls*"}, []string{"-m", "ApexClass"}, "Greeter.cls", ""},
		{"nothing ignored", nil, []string{"-m", "ApexClass"}, "Greeter.cls GreeterTest.cls Remote.cls", ""},
		{"the -meta.xml file", []string{"**/GreeterTest.cls-meta.xml", "**/Remote.cls-meta.xml"}, []string{"-m", "ApexClass"}, "Greeter.cls", ""},
		{"only the content of a class of the project", []string{"**/GreeterTest.cls"}, []string{"-m", "ApexClass"}, "", "Error (NoSourceIgnoreError): "},
		{"only the content of a class of the org", []string{"**/Remote.cls"}, []string{"-m", "ApexClass"}, "", "Error (NoSourceIgnoreError): "},
		{"to an output directory", []string{"**/Greeter*"}, []string{"-m", "ApexClass", "--output-dir", "other"}, "other/Remote.cls", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, fake, project := deploySetup(t)
			fake.retrieveZip = retrieveZip(t, remote)
			writeForceIgnore(t, project, tt.patterns...)
			out, errOut, status := run(append([]string{"project", "retrieve", "start"}, tt.args...)...)
			if tt.err != "" {
				if status != 1 || !strings.HasPrefix(errOut, tt.err) {
					t.Errorf("status %d, stderr %q", status, errOut)
				}
			} else if status != 0 {
				t.Fatalf("status %d, stderr %s", status, errOut)
			}
			var written []string
			for _, name := range []string{"Greeter.cls", "GreeterTest.cls", "Remote.cls"} {
				if content, _ := os.ReadFile(filepath.Join(project, filepath.FromSlash(directory+name))); strings.Contains(string(content), "/* org */") {
					written = append(written, name)
				} else if strings.Contains(out, directory+name+" ") {
					t.Errorf("%s is reported and was not written", name)
				}
				if content, _ := os.ReadFile(filepath.Join(project, "other", "main", "default", "classes", name)); len(content) > 0 {
					written = append(written, "other/"+name)
				}
			}
			if got := strings.Join(written, " "); got != tt.written {
				t.Errorf("written = %s, want %s", got, tt.written)
			}
		})
	}
}

func TestRetrieveOfAnIgnoredObjectLeavesItsFields(t *testing.T) {
	_, fake, project := deploySetup(t)
	fake.retrieveZip = retrieveZip(t, map[string]string{
		"objects/Invoice__c.object": `<?xml version="1.0" encoding="UTF-8"?>
<CustomObject xmlns="http://soap.sforce.com/2006/04/metadata"><fields><fullName>Amount__c</fullName><label>From org</label><type>Number</type></fields><label>From org</label></CustomObject>`,
		"package.xml": "<Package/>",
	})
	object := filepath.Join(project, "force-app", "main", "default", "objects", "Invoice__c")
	fromOrg := func(name string) bool {
		return strings.Contains(readFile(t, filepath.Join(object, filepath.FromSlash(name))), "From org")
	}
	writeForceIgnore(t, project, "**/Invoice__c.object-meta.xml")
	if _, errOut, status := run("project", "retrieve", "start", "-m", "CustomObject:Invoice__c"); status != 0 {
		t.Fatalf("status %d, stderr %s", status, errOut)
	}
	if fromOrg("Invoice__c.object-meta.xml") || fromOrg("fields/Amount__c.field-meta.xml") {
		t.Error("a file of an ignored object was written")
	}
	writeForceIgnore(t, project, "**/Amount__c.field-meta.xml")
	if _, errOut, status := run("project", "retrieve", "start", "-m", "CustomObject:Invoice__c"); status != 0 {
		t.Fatalf("status %d, stderr %s", status, errOut)
	}
	if !fromOrg("Invoice__c.object-meta.xml") || fromOrg("fields/Amount__c.field-meta.xml") {
		t.Error("an ignored field was written, or its object was not")
	}
}

func TestRetrieveOfAnIgnoredPathRetrievesNothing(t *testing.T) {
	_, fake, project := deploySetup(t)
	fake.retrieveZip = retrieveZip(t, map[string]string{"package.xml": "<Package/>"})
	writeForceIgnore(t, project, "**/GreeterTest.cls*")
	out, errOut, status := run("project", "retrieve", "start", "-d", "force-app/main/default/classes/GreeterTest.cls")
	if status != 0 || !strings.HasSuffix(out, "Nothing retrieved\n") {
		t.Errorf("status %d, stderr %q\n%s", status, errOut, out)
	}
	if fake.options != "" {
		t.Errorf("the org was asked for %s", fake.options)
	}
}

func TestRetrieveOfRemoteChangesLeavesIgnoredFiles(t *testing.T) {
	org, fake, project := trackedDeploySetup(t)
	classes := filepath.Join(project, "force-app", "main", "default", "classes")
	writeForceIgnore(t, project, "**/GreeterTest.cls*", "**/Remote.cls*")
	// In the org, Greeter changed, Remote is new and GreeterTest was
	// deleted.
	org.queries["RevisionCounter > 1"] = []map[string]interface{}{
		sourceMemberRecord("ApexClass", "Greeter", 2, false), sourceMemberRecord("ApexClass", "Remote", 3, false), sourceMemberRecord("ApexClass", "GreeterTest", 4, true),
	}
	org.queries["RevisionCounter > 4"] = nil
	fake.retrieveZip = retrieveZip(t, map[string]string{
		"classes/Greeter.cls":          "public class Greeter { /* org */ }",
		"classes/Greeter.cls-meta.xml": greeterMeta,
		"classes/Remote.cls":           "public class Remote {}",
		"classes/Remote.cls-meta.xml":  greeterMeta,
		"package.xml":                  "<Package/>",
	})
	// A path whose files are ignored does not retrieve the other changes.
	out, errOut, status := run("project", "retrieve", "start", "-d", filepath.Join(classes, "GreeterTest.cls"))
	if status != 0 || !strings.HasSuffix(out, "Nothing retrieved\n") || fake.options != "" {
		t.Errorf("ignored path: status %d, stderr %q, request %q\n%s", status, errOut, fake.options, out)
	}
	out, errOut, status = run("project", "retrieve", "start")
	if status != 0 {
		t.Fatalf("status %d, stderr %s\n%s", status, errOut, out)
	}
	if got := readFile(t, filepath.Join(classes, "Greeter.cls")); got != "public class Greeter { /* org */ }" {
		t.Errorf("Greeter = %q", got)
	}
	if _, err := os.Stat(filepath.Join(classes, "Remote.cls")); !os.IsNotExist(err) {
		t.Error("an ignored class was written")
	}
	if _, err := os.Stat(filepath.Join(classes, "GreeterTest.cls")); err != nil {
		t.Errorf("an ignored class was deleted: %v", err)
	}
	if strings.Contains(out, "Remote") || strings.Contains(out, "GreeterTest") {
		t.Errorf("ignored classes are reported:\n%s", out)
	}
	// The changes that were not applied are not recorded as retrieved.
	_, revisionFile := trackingPaths(t)
	if got := strings.Count(readFile(t, revisionFile), `"lastRetrievedFromServer": null`); got != 2 {
		t.Errorf("%d members are not in sync, want 2", got)
	}
}
