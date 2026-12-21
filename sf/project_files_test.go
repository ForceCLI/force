package sf

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// addNamedComponents adds to the project of newSourceProject a second field
// and a validation rule of its object, a layout, a flow, and an Apex class in a
// subdirectory.
func addNamedComponents(t *testing.T, project string) {
	t.Helper()
	const head = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"
	const xmlns = " xmlns=\"http://soap.sforce.com/2006/04/metadata\">"
	for name, content := range map[string]string{
		"objects/Invoice__c/fields/Total__c.field-meta.xml":                   head + "<CustomField" + xmlns + "<fullName>Total__c</fullName><label>Total</label><type>Number</type></CustomField>\n",
		"objects/Invoice__c/validationRules/Positive.validationRule-meta.xml": head + "<ValidationRule" + xmlns + "<fullName>Positive</fullName><active>true</active><errorConditionFormula>Amount__c &lt; 0</errorConditionFormula><errorMessage>No</errorMessage></ValidationRule>\n",
		"layouts/Invoice__c-Invoice Layout.layout-meta.xml":                   head + "<Layout" + xmlns + "</Layout>\n",
		"flows/Send_Invoice.flow-meta.xml":                                    head + "<Flow" + xmlns + "</Flow>\n",
		"classes/service/Mailer.cls":                                          "public class Mailer {}",
		"classes/service/Mailer.cls-meta.xml":                                 greeterMeta,
	} {
		path := filepath.Join(project, "force-app", "main", "default", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSourceComponentsAreFoundByName(t *testing.T) {
	const fields = "force-app/main/default/objects/Invoice__c/fields/"
	fullName := regexp.MustCompile("<fullName>(.*?)</fullName>")
	tests := []struct {
		name string
		args []string
		// files are the converted files without package.xml.
		files string
		// object lists the parts of the converted Invoice__c.object.
		object string
		// label is whether the object's own properties are converted.
		label bool
	}{
		{"field", []string{"-m", "CustomField:Invoice__c.Amount__c"}, "objects/Invoice__c.object", "Amount__c", false},
		{"field in another case", []string{"-m", "CustomField:invoice__C.amount__C"}, "objects/Invoice__c.object", "Amount__c", false},
		{"two fields of one object", []string{"-m", "CustomField:Invoice__c.Amount__c", "-m", "CustomField:Invoice__c.Total__c"}, "objects/Invoice__c.object", "Amount__c Total__c", false},
		{"two field files of one object", []string{"-p", fields + "Amount__c.field-meta.xml", "-p", fields + "Total__c.field-meta.xml"}, "objects/Invoice__c.object", "Amount__c Total__c", false},
		{"field and validation rule", []string{"-m", "CustomField:Invoice__c.Amount__c", "-m", "ValidationRule:Invoice__c.Positive"}, "objects/Invoice__c.object", "Amount__c Positive", false},
		{"every field", []string{"-m", "CustomField"}, "objects/Invoice__c.object", "Amount__c Total__c", false},
		{"every field by wildcard", []string{"-m", "CustomField:*"}, "objects/Invoice__c.object", "Amount__c Total__c", false},
		{"object and one of its fields", []string{"-m", "CustomObject:Invoice__c", "-m", "CustomField:Invoice__c.Amount__c"}, "objects/Invoice__c.object", "Amount__c Total__c Positive", true},
		{"object named twice", []string{"-m", "CustomObject:Invoice__c", "-m", "CustomObject:Invoice__c"}, "objects/Invoice__c.object", "Amount__c Total__c Positive", true},
		{"layout", []string{"-m", "Layout:Invoice__c-Invoice Layout"}, "layouts/Invoice__c-Invoice Layout.layout", "", false},
		{"flow", []string{"-m", "Flow:Send_Invoice"}, "flows/Send_Invoice.flow", "", false},
		{"class in a subdirectory", []string{"-m", "ApexClass:Mailer"}, "classes/Mailer.cls classes/Mailer.cls-meta.xml", "", false},
	}
	for _, ignored := range []bool{false, true} {
		for _, tt := range tests {
			name := tt.name
			if ignored {
				name += " with an ignored file in the project"
			}
			t.Run(name, func(t *testing.T) {
				home := useTempHome(t)
				project := newSourceProject(t, home)
				addNamedComponents(t, project)
				if ignored {
					// The files are then read from a copy of the project.
					os.WriteFile(filepath.Join(project, ".forceignore"), []byte("**/GreeterTest.cls\n"), 0o644)
				}
				out := filepath.Join(home, "out")
				if _, errOut, status := run(append([]string{"project", "convert", "source", "-d", out}, tt.args...)...); status != 0 {
					t.Fatalf("status %d, stderr %s", status, errOut)
				}
				if got := strings.Join(convertedFiles(out), " "); got != tt.files {
					t.Errorf("files = %s, want %s", got, tt.files)
				}
				if tt.object == "" {
					return
				}
				object := readFile(t, filepath.Join(out, "objects", "Invoice__c.object"))
				var parts []string
				for _, match := range fullName.FindAllStringSubmatch(object, -1) {
					parts = append(parts, match[1])
				}
				if got := strings.Join(parts, " "); got != tt.object {
					t.Errorf("parts of the object = %s, want %s", got, tt.object)
				}
				if got := strings.Contains(object, "<pluralLabel>Invoices</pluralLabel>"); got != tt.label {
					t.Errorf("object properties converted = %v, want %v", got, tt.label)
				}
			})
		}
	}
}

func TestSourceComponentsThatDoNotExistAreReported(t *testing.T) {
	project := newSourceProject(t, useTempHome(t))
	os.WriteFile(filepath.Join(project, ".forceignore"), []byte("**/GreeterTest.cls\n"), 0o644)
	for _, name := range []string{"CustomField:Invoice__c.Missing__c", "CustomField:Missing__c.Amount__c", "CustomField:Amount__c", "ValidationRule", "Layout:Missing", "ApexClass:GreeterTest"} {
		_, errOut, status := run("project", "convert", "source", "-m", name, "-d", "out")
		if status != 1 || !strings.Contains(errOut, "No source-backed components present in the package for "+name+".") {
			t.Errorf("%s: status %d, stderr %q", name, status, errOut)
		}
	}
}

func TestReadingSourceDeletesTheCopyWithoutIgnoredFiles(t *testing.T) {
	project := newSourceProject(t, useTempHome(t))
	os.WriteFile(filepath.Join(project, ".forceignore"), []byte("**/GreeterTest.cls\n"), 0o644)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	run("project", "convert", "source", "-m", "ApexClass:Greeter", "-m", "ApexClass:Missing", "-d", "out")
	run("project", "convert", "source", "-m", "ApexClass:Greeter", "-d", "out")
	left, err := filepath.Glob(filepath.Join(temp, "sf-forceignore*"))
	if err != nil || len(left) != 0 {
		t.Errorf("copies left = %v, err = %v", left, err)
	}
}

func TestFoldersAreConvertedWithTheirOwnFiles(t *testing.T) {
	project := newSourceProject(t, useTempHome(t))
	root := filepath.Join(project, "force-app", "main", "default")
	for name, content := range map[string]string{
		"reports/Sales.reportFolder-meta.xml":       "<ReportFolder/>",
		"reports/Sales/All.report-meta.xml":         "<Report/>",
		"reports/Sales/East.reportFolder-meta.xml":  "<ReportFolder/>",
		"reports/Sales/East/Q1.report-meta.xml":     "<Report/>",
		"reports/Empty.reportFolder-meta.xml":       "<ReportFolder/>",
		"dashboards/Team.dashboardFolder-meta.xml":  "<DashboardFolder/>",
		"dashboards/Team/Goals.dashboard-meta.xml":  "<Dashboard/>",
		"email/Notices.emailFolder-meta.xml":        "<EmailFolder/>",
		"email/Notices/Late.emailFolder-meta.xml":   "<EmailFolder/>",
		"email/Notices/Late/Overdue.email":          "Pay",
		"email/Notices/Late/Overdue.email-meta.xml": "<EmailTemplate/>",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name    string
		args    []string
		files   string
		members string
	}{
		{"report folder", []string{"-m", "Report:Sales"}, "reports/Sales-meta.xml reports/Sales/All.report reports/Sales/East-meta.xml reports/Sales/East/Q1.report", "Sales Sales/All Sales/East Sales/East/Q1"},
		{"nested report folder", []string{"-m", "Report:Sales/East"}, "reports/Sales/East-meta.xml reports/Sales/East/Q1.report", "Sales/East Sales/East/Q1"},
		{"folder without reports", []string{"-m", "Report:Empty"}, "reports/Empty-meta.xml", "Empty"},
		{"report", []string{"-m", "Report:Sales/All"}, "reports/Sales/All.report", "Sales/All"},
		{"dashboard folder", []string{"-m", "Dashboard:Team"}, "dashboards/Team-meta.xml dashboards/Team/Goals.dashboard", "Team Team/Goals"},
		{"email folder", []string{"-m", "EmailTemplate:Notices"}, "email/Notices-meta.xml email/Notices/Late-meta.xml email/Notices/Late/Overdue.email email/Notices/Late/Overdue.email-meta.xml", "Notices Notices/Late Notices/Late/Overdue"},
		{"directory of a type", []string{"-p", "force-app/main/default/reports"}, "reports/Empty-meta.xml reports/Sales-meta.xml reports/Sales/All.report reports/Sales/East-meta.xml reports/Sales/East/Q1.report", "Empty Sales Sales/All Sales/East Sales/East/Q1"},
	}
	member := regexp.MustCompile("<members>(.*?)</members>")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := t.TempDir()
			if _, errOut, status := run(append([]string{"project", "convert", "source", "-d", out}, tt.args...)...); status != 0 {
				t.Fatalf("status %d, stderr %s", status, errOut)
			}
			if got := strings.Join(convertedFiles(out), " "); got != tt.files {
				t.Errorf("files = %s\nwant %s", got, tt.files)
			}
			var members []string
			for _, match := range member.FindAllStringSubmatch(readFile(t, filepath.Join(out, "package.xml")), -1) {
				members = append(members, match[1])
			}
			if got := strings.Join(members, " "); got != tt.members {
				t.Errorf("members = %s, want %s", got, tt.members)
			}
		})
	}

	set := &sourceSet{roots: []string{root}}
	for metadataPath, want := range map[string]string{
		"reports/Sales-meta.xml":      "reports/Sales.reportFolder-meta.xml",
		"reports/Sales/East-meta.xml": "reports/Sales/East.reportFolder-meta.xml",
	} {
		if got := set.localPaths(metadataPath); len(got) != 1 || got[0] != filepath.Join(root, filepath.FromSlash(want)) {
			t.Errorf("local paths of %s = %v, want %s", metadataPath, got, want)
		}
	}
}

// convertedFiles returns the files under dir other than package.xml, sorted.
func convertedFiles(dir string) []string {
	var files []string
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && info.Name() != "package.xml" {
			relative, _ := filepath.Rel(dir, path)
			files = append(files, filepath.ToSlash(relative))
		}
		return nil
	})
	sort.Strings(files)
	return files
}
