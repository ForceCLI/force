package lib

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAsyncApexJobQuery(t *testing.T) {
	const fields = "SELECT Id, JobType, Status, ExtendedStatus, ApexClass.Name, ApexClass.NamespacePrefix, MethodName, JobItemsProcessed, TotalJobItems, NumberOfErrors, CreatedDate, CompletedDate, CreatedBy.Name FROM AsyncApexJob"
	const order = " ORDER BY CreatedDate DESC"
	tests := []struct {
		name   string
		filter AsyncApexJobFilter
		want   string
	}{
		{
			name: "excludes tokens, batch workers, and queued scheduled jobs by default",
			want: fields + " WHERE JobType NOT IN ('ApexToken', 'BatchApexWorker') AND (JobType != 'ScheduledApex' OR Status != 'Queued')" + order + " LIMIT 100",
		},
		{
			name:   "includes every job with IncludeAll",
			filter: AsyncApexJobFilter{IncludeAll: true, Limit: 500},
			want:   fields + order + " LIMIT 500",
		},
		{
			name:   "selects the listed job types without the default exclusions",
			filter: AsyncApexJobFilter{JobTypes: []string{"ScheduledApex", "BatchApexWorker"}},
			want:   fields + " WHERE JobType IN ('ScheduledApex', 'BatchApexWorker')" + order + " LIMIT 100",
		},
		{
			name:   "combines status and class filters with the default exclusions",
			filter: AsyncApexJobFilter{Statuses: []string{"Processing", "Failed"}, ClassNames: []string{"Cleanup"}, Limit: 10},
			want:   fields + " WHERE JobType NOT IN ('ApexToken', 'BatchApexWorker') AND (JobType != 'ScheduledApex' OR Status != 'Queued') AND Status IN ('Processing', 'Failed') AND ApexClass.Name IN ('Cleanup')" + order + " LIMIT 10",
		},
		{
			name:   "escapes quotes and backslashes in filter values",
			filter: AsyncApexJobFilter{IncludeAll: true, ClassNames: []string{`O'Brien\`}},
			want:   fields + ` WHERE ApexClass.Name IN ('O\'Brien\\')` + order + " LIMIT 100",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := AsyncApexJobQuery(tt.filter); got != tt.want {
				t.Errorf("query =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestAsyncApexJobsDecodesRecords(t *testing.T) {
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"totalSize":2,"done":true,"records":[
			{"attributes":{"type":"AsyncApexJob"},"Id":"707000000000001AAA","JobType":"BatchApex","Status":"Processing","ExtendedStatus":null,
				"ApexClass":{"attributes":{"type":"ApexClass"},"Name":"Cleanup","NamespacePrefix":"pkg"},"MethodName":null,
				"JobItemsProcessed":12,"TotalJobItems":40,"NumberOfErrors":3,
				"CreatedDate":"2026-01-02T03:04:05.000+0000","CompletedDate":null,
				"CreatedBy":{"attributes":{"type":"User"},"Name":"Jane Doe"}},
			{"attributes":{"type":"AsyncApexJob"},"Id":"707000000000002AAA","JobType":"Future","Status":"Failed","ExtendedStatus":"Divide by 0",
				"ApexClass":{"attributes":{"type":"ApexClass"},"Name":"Reindex","NamespacePrefix":null},"MethodName":"later",
				"JobItemsProcessed":0,"TotalJobItems":0,"NumberOfErrors":1,
				"CreatedDate":"2026-01-02T03:00:00.000+0000","CompletedDate":"2026-01-02T03:00:07.000+0000",
				"CreatedBy":null}
		]}`)
	}))
	defer server.Close()

	f := &Force{Credentials: &ForceSession{InstanceUrl: server.URL, AccessToken: "token"}}
	jobs, err := f.AsyncApexJobs(AsyncApexJobFilter{Statuses: []string{"Processing", "Failed"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "FROM AsyncApexJob") || !strings.Contains(query, "Status IN ('Processing', 'Failed')") {
		t.Errorf("query = %q", query)
	}

	want := []AsyncApexJob{
		{
			Id:                "707000000000001AAA",
			JobType:           "BatchApex",
			Status:            "Processing",
			ApexClassName:     "pkg.Cleanup",
			JobItemsProcessed: 12,
			TotalJobItems:     40,
			NumberOfErrors:    3,
			CreatedDate:       time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			CreatedByName:     "Jane Doe",
		},
		{
			Id:             "707000000000002AAA",
			JobType:        "Future",
			Status:         "Failed",
			ExtendedStatus: "Divide by 0",
			ApexClassName:  "Reindex",
			MethodName:     "later",
			NumberOfErrors: 1,
			CreatedDate:    time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC),
			CompletedDate:  time.Date(2026, 1, 2, 3, 0, 7, 0, time.UTC),
		},
	}
	if len(jobs) != len(want) {
		t.Fatalf("jobs = %+v", jobs)
	}
	for i := range want {
		got := jobs[i]
		if !got.CreatedDate.Equal(want[i].CreatedDate) || !got.CompletedDate.Equal(want[i].CompletedDate) {
			t.Errorf("job %d dates = %v, %v; want %v, %v", i, got.CreatedDate, got.CompletedDate, want[i].CreatedDate, want[i].CompletedDate)
		}
		got.CreatedDate, got.CompletedDate = want[i].CreatedDate, want[i].CompletedDate
		if got != want[i] {
			t.Errorf("job %d = %+v, want %+v", i, got, want[i])
		}
	}
	if jobs[0].Done() {
		t.Errorf("a Processing job reports Done")
	}
	if !jobs[1].Done() {
		t.Errorf("a Failed job does not report Done")
	}
}

func TestAsyncApexJobsReturnsQueryError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `[{"message":"sObject type 'AsyncApexJob' is not supported.","errorCode":"INVALID_TYPE"}]`)
	}))
	defer server.Close()

	f := &Force{Credentials: &ForceSession{InstanceUrl: server.URL, AccessToken: "token"}}
	if _, err := f.AsyncApexJobs(AsyncApexJobFilter{}); err == nil || !strings.Contains(err.Error(), "is not supported") {
		t.Errorf("err = %v", err)
	}
}

func TestAsyncApexJobsListsUnfinishedJobsFirst(t *testing.T) {
	// The records are in the order of the query: CreatedDate from latest to
	// earliest. The ApexToken and TestRequest jobs are finished and have no
	// CompletedDate.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"totalSize":6,"done":true,"records":[
			{"Id":"707000000000006AAA","JobType":"ApexToken","Status":"Completed","ApexClass":null,"CreatedDate":"2026-01-02T06:00:00.000+0000","CompletedDate":null},
			{"Id":"707000000000005AAA","JobType":"BatchApex","Status":"Completed","CreatedDate":"2026-01-02T05:00:00.000+0000","CompletedDate":"2026-01-02T05:30:00.000+0000"},
			{"Id":"707000000000004AAA","JobType":"Queueable","Status":"Queued","CreatedDate":"2026-01-02T04:00:00.000+0000","CompletedDate":null},
			{"Id":"707000000000003AAA","JobType":"TestRequest","Status":"Completed","CreatedDate":"2026-01-02T03:00:00.000+0000","CompletedDate":null},
			{"Id":"707000000000002AAA","JobType":"BatchApex","Status":"Processing","CreatedDate":"2026-01-02T02:00:00.000+0000","CompletedDate":null},
			{"Id":"707000000000001AAA","JobType":"Queueable","Status":"Failed","CreatedDate":"2026-01-02T01:00:00.000+0000","CompletedDate":null}
		]}`)
	}))
	defer server.Close()

	f := &Force{Credentials: &ForceSession{InstanceUrl: server.URL, AccessToken: "token"}}
	jobs, err := f.AsyncApexJobs(AsyncApexJobFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, job := range jobs {
		got = append(got, job.Id[14:15]+" "+job.Status)
	}
	want := []string{"4 Queued", "2 Processing", "6 Completed", "5 Completed", "3 Completed", "1 Failed"}
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestGetBatchQueueStatusCountsUnfinishedBatchJobsAndTokens(t *testing.T) {
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"totalSize":5,"done":true,"records":[
			{"attributes":{"type":"AggregateResult"},"JobType":"BatchApex","Status":"Holding","total":12},
			{"attributes":{"type":"AggregateResult"},"JobType":"BatchApex","Status":"Queued","total":1},
			{"attributes":{"type":"AggregateResult"},"JobType":"BatchApex","Status":"Preparing","total":1},
			{"attributes":{"type":"AggregateResult"},"JobType":"BatchApex","Status":"Processing","total":3},
			{"attributes":{"type":"AggregateResult"},"JobType":"ApexToken","Status":"Queued","total":2},
			{"attributes":{"type":"AggregateResult"},"JobType":"ApexToken","Status":"Holding","total":1}
		]}`)
	}))
	defer server.Close()

	f := &Force{Credentials: &ForceSession{InstanceUrl: server.URL, AccessToken: "token"}}
	got, err := f.GetBatchQueueStatus()
	if err != nil {
		t.Fatal(err)
	}
	if want := (BatchQueueStatus{Active: 5, Holding: 12, PendingTokens: 3}); got != want {
		t.Errorf("status = %+v, want %+v", got, want)
	}
	for _, want := range []string{"COUNT(Id) total", "JobType IN ('BatchApex', 'ApexToken')", "Status IN ('Holding', 'Queued', 'Preparing', 'Processing')", "GROUP BY JobType, Status"} {
		if !strings.Contains(query, want) {
			t.Errorf("query missing %q: %s", want, query)
		}
	}
}

func TestGetBatchQueueStatusWithNoUnfinishedJobs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"totalSize":0,"done":true,"records":[]}`)
	}))
	defer server.Close()

	f := &Force{Credentials: &ForceSession{InstanceUrl: server.URL, AccessToken: "token"}}
	got, err := f.GetBatchQueueStatus()
	if err != nil {
		t.Fatal(err)
	}
	if got != (BatchQueueStatus{}) {
		t.Errorf("status = %+v, want zero counts", got)
	}
}
