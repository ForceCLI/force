package sf

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	forceConfig "github.com/ForceCLI/force/config"
	"github.com/ForceCLI/force/lib"
)

// saveForceLogin stores a login for the fake org in the force config
// directory of the temporary home, as "force login" does.
func saveForceLogin(t *testing.T, org *fakeOrg, account string, active bool) {
	t.Helper()
	session := lib.ForceSession{
		AccessToken: fakeToken,
		InstanceUrl: org.URL,
		EndpointUrl: org.URL,
		UserInfo: &lib.UserInfo{
			UserName: account,
			OrgId:    "00D000000000000",
			UserId:   "005000000000001AAA",
		},
		SessionOptions: &lib.SessionOptions{ApiVersion: "67.0"},
	}
	body, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	if err := forceConfig.Config.Save("accounts", account, string(body)); err != nil {
		t.Fatal(err)
	}
	if active {
		if err := forceConfig.Config.Save("current", "account", account); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTargetOrgNamesALoginSavedByForce(t *testing.T) {
	home := useTempHome(t)
	org := newFakeOrg(t)
	saveForceLogin(t, org, "scratch@example.com", false)
	org.rawQueries["FROM Account"] = accountQueryResponse

	out, errOut, status := run("data", "query", "-o", "scratch@example.com", "-q", "SELECT Name, Phone, Owner.Username FROM Account")
	if status != 0 {
		t.Fatalf("status %d, stderr %q", status, errOut)
	}
	if !strings.Contains(out, "Total number of records retrieved") {
		t.Errorf("query output:\n%s", out)
	}
	// The login stays in force's config directory; nothing is copied to the
	// sf state directory.
	if _, err := lib.ReadSFDXAuthFields("scratch@example.com"); err == nil {
		t.Errorf("an sf authorization file was written for a force login")
	}
	if entries, _ := os.ReadDir(filepath.Join(home, ".sfdx")); len(entries) != 0 {
		t.Errorf("sf state directory has %d entries, want none", len(entries))
	}
}

func TestTargetOrgDefaultsToTheActiveForceLogin(t *testing.T) {
	useTempHome(t)
	org := newFakeOrg(t)
	saveForceLogin(t, org, "scratch@example.com", true)
	org.rawQueries["FROM Account"] = accountQueryResponse

	if _, errOut, status := run("data", "query", "-q", "SELECT Name, Phone, Owner.Username FROM Account"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, errOut)
	}

	// An sf target-org config value is used before force's active login.
	t.Setenv("SF_TARGET_ORG", "nobody@example.com")
	_, errOut, status := run("data", "query", "-q", "SELECT Name FROM Account")
	if status == 0 || !strings.Contains(errOut, "No authorization information found for nobody@example.com.") {
		t.Errorf("with target-org set: status %d, stderr %q", status, errOut)
	}
}

func TestTargetOrgWithoutAnyLoginReportsNoDefaultEnvironment(t *testing.T) {
	useTempHome(t)
	_, errOut, status := run("data", "query", "-q", "SELECT Name FROM Account")
	if status == 0 || !strings.Contains(errOut, "No default environment found.") {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
	_, errOut, _ = run("data", "query", "-o", "missing@example.com", "-q", "SELECT Name FROM Account")
	if !strings.Contains(errOut, "No authorization information found for missing@example.com.") {
		t.Errorf("stderr %q", errOut)
	}
}

// A synchronous run of a test level has no tests to name, and
// runTestsSynchronous answers "Provide a tests array."  sf sends it to
// runTestsAsynchronous and waits for the results.
func TestLogicRunTestSynchronousTestLevelRunsAsynchronouslyAndWaits(t *testing.T) {
	org := loggedInFakeOrg(t)
	request := serveTestRun(org)
	previous := testPollInterval
	testPollInterval = time.Millisecond
	defer func() { testPollInterval = previous }()

	out, errOut, status := run("logic", "run", "test", "--test-category", "Apex", "--test-level", "RunLocalTests", "--synchronous")
	if status != 100 {
		t.Fatalf("status %d, stderr %q", status, errOut)
	}
	if *request != `{"testLevel":"RunLocalTests","category":["Apex"],"skipCodeCoverage":true}` {
		t.Errorf("request = %s", *request)
	}
	for _, r := range org.requests {
		if strings.Contains(r, "runTestsSynchronous") {
			t.Errorf("sent %s", r)
		}
	}
	if !strings.Contains(out, "GreeterTest.passes") {
		t.Errorf("report lacks the test results:\n%s", out)
	}

	// With --json sf prints the Id of the run instead of waiting.
	out, _, status = run("logic", "run", "test", "--test-category", "Apex", "--test-level", "RunLocalTests", "--synchronous", "--json")
	if status != 0 || !strings.Contains(out, `"testRunId": "707000000000001AAA"`) {
		t.Errorf("--json: status %d\n%s", status, out)
	}
}
