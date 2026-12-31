package command

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	. "github.com/ForceCLI/force/lib"
	"github.com/spf13/pflag"
)

func parseJobFilter(t *testing.T, args ...string) (AsyncApexJobFilter, error) {
	t.Helper()
	flags := pflag.NewFlagSet("jobs", pflag.ContinueOnError)
	addJobFilterFlags(flags)
	if err := flags.Parse(args); err != nil {
		t.Fatal(err)
	}
	return jobFilter(flags)
}

func TestJobFilterReadsFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want AsyncApexJobFilter
	}{
		{
			name: "defaults",
			want: AsyncApexJobFilter{Limit: 100},
		},
		{
			name: "repeated and comma-separated values",
			args: []string{"--type", "BatchApex", "-t", "Queueable", "--status", "Processing,Failed", "--class", "Cleanup", "--all", "--limit", "25"},
			want: AsyncApexJobFilter{
				JobTypes:   []string{"BatchApex", "Queueable"},
				Statuses:   []string{"Processing", "Failed"},
				ClassNames: []string{"Cleanup"},
				IncludeAll: true,
				Limit:      25,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseJobFilter(t, tt.args...)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.JobTypes) == 0 {
				got.JobTypes = nil
			}
			if len(got.Statuses) == 0 {
				got.Statuses = nil
			}
			if len(got.ClassNames) == 0 {
				got.ClassNames = nil
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("filter = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestJobFilterRejectsLimitBelowOne(t *testing.T) {
	if _, err := parseJobFilter(t, "--limit", "0"); err == nil || !strings.Contains(err.Error(), "--limit must be at least 1") {
		t.Errorf("err = %v", err)
	}
}

func TestJobsCommandRejectsIntervalBelowOneSecond(t *testing.T) {
	if err := jobsCmd.ParseFlags([]string{"--interval", "100ms"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { jobsCmd.Flags().Set("interval", "5s") })
	if err := jobsCmd.RunE(jobsCmd, nil); err == nil || !strings.Contains(err.Error(), "--interval must be at least 1s") {
		t.Errorf("err = %v", err)
	}
}

func TestListJobsPrintsJobsMatchingFilter(t *testing.T) {
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"totalSize":1,"done":true,"records":[
			{"attributes":{"type":"AsyncApexJob"},"Id":"707000000000002AAA","JobType":"Future","Status":"Failed","ExtendedStatus":"Divide by 0",
				"ApexClass":{"attributes":{"type":"ApexClass"},"Name":"Reindex","NamespacePrefix":null},"MethodName":"later",
				"JobItemsProcessed":0,"TotalJobItems":0,"NumberOfErrors":1,
				"CreatedDate":"2026-01-02T03:00:00.000+0000","CompletedDate":"2026-01-02T03:00:07.000+0000",
				"CreatedBy":{"attributes":{"type":"User"},"Name":"Jane Doe"}}
		]}`)
	}))
	t.Cleanup(server.Close)
	origForce := force
	t.Cleanup(func() { force = origForce })
	force = NewForce(&ForceSession{AccessToken: "token", InstanceUrl: server.URL})

	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	listJobs(AsyncApexJobFilter{Statuses: []string{"Failed"}, Limit: 5}, "csv")
	w.Close()
	os.Stdout = origStdout
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(query, "FROM AsyncApexJob") || !strings.Contains(query, "Status IN ('Failed')") || !strings.HasSuffix(query, "LIMIT 5") {
		t.Errorf("query = %q", query)
	}
	for _, want := range []string{`"ApexClass.Name"`, `"CreatedBy.Name"`, `"707000000000002AAA"`, `"Divide by 0"`, `"Jane Doe"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output missing %s:\n%s", want, out)
		}
	}
}
