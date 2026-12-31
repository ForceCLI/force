package lib

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// AsyncApexJobTypes are the values of AsyncApexJob.JobType.
var AsyncApexJobTypes = []string{
	"ApexToken",
	"BatchApex",
	"BatchApexWorker",
	"Future",
	"Queueable",
	"ScheduledApex",
	"SharingRecalculation",
	"TestRequest",
	"TestWorker",
}

// AsyncApexJobStatuses are the values of AsyncApexJob.Status.
var AsyncApexJobStatuses = []string{
	"Holding",
	"Queued",
	"Preparing",
	"Processing",
	"Completed",
	"Failed",
	"Aborted",
}

// DefaultAsyncApexJobLimit is the maximum number of jobs returned when the
// filter does not set a limit.
const DefaultAsyncApexJobLimit = 100

// AsyncApexJob is a record of the AsyncApexJob object: a batch, queueable,
// future, scheduled, or test job in the Apex job queue.
type AsyncApexJob struct {
	Id      string
	JobType string
	Status  string
	// ExtendedStatus is the first error message of a failed job, or empty.
	ExtendedStatus string
	// ApexClassName includes the namespace prefix, as in "pkg.Cleanup".
	ApexClassName string
	// MethodName is set for future jobs.
	MethodName string
	// JobItemsProcessed and TotalJobItems count the batches of a batch job.
	JobItemsProcessed int
	TotalJobItems     int
	// NumberOfErrors is the number of batches that failed.
	NumberOfErrors int
	CreatedDate    time.Time
	// CompletedDate is zero until the job is completed, failed, or aborted.
	// Salesforce also leaves it empty on some finished jobs; see
	// AsyncApexJobQuery.
	CompletedDate time.Time
	CreatedByName string
}

// Done reports whether the job has stopped: it completed, failed, or was
// aborted.
func (j AsyncApexJob) Done() bool {
	switch j.Status {
	case "Completed", "Failed", "Aborted":
		return true
	}
	return false
}

// AsyncApexJobFilter selects the jobs that AsyncApexJobQuery returns. An
// empty list does not restrict the field it applies to.
type AsyncApexJobFilter struct {
	JobTypes   []string
	Statuses   []string
	ClassNames []string
	// IncludeAll includes the ApexToken jobs, the BatchApexWorker jobs, and
	// the queued ScheduledApex jobs that are left out when JobTypes is
	// empty.
	IncludeAll bool
	// Limit is the maximum number of jobs. Zero means
	// DefaultAsyncApexJobLimit.
	Limit int
}

var soqlStringEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

func soqlStringList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = "'" + soqlStringEscaper.Replace(v) + "'"
	}
	return strings.Join(quoted, ", ")
}

// AsyncApexJobQuery returns the SOQL query for the jobs matching filter,
// ordered by CreatedDate from latest to earliest.
//
// The query does not order by CompletedDate because Salesforce leaves it
// empty on some finished jobs: completed ApexToken and TestRequest jobs and
// a failed Queueable job have been observed without one.
//
// When filter.JobTypes is empty and filter.IncludeAll is false, the query
// excludes three kinds of record. Salesforce creates an ApexToken job for
// every call to Database.executeBatch, and a BatchApexWorker job for every
// 10,000 records a batch job processes, in addition to the BatchApex job. A
// ScheduledApex job has the status Queued for as long as its schedule has a
// next run, so an org has one such record per scheduled job.
func AsyncApexJobQuery(filter AsyncApexJobFilter) string {
	var conditions []string
	if len(filter.JobTypes) > 0 {
		conditions = append(conditions, fmt.Sprintf("JobType IN (%s)", soqlStringList(filter.JobTypes)))
	} else if !filter.IncludeAll {
		conditions = append(conditions,
			"JobType NOT IN ('ApexToken', 'BatchApexWorker')",
			"(JobType != 'ScheduledApex' OR Status != 'Queued')",
		)
	}
	if len(filter.Statuses) > 0 {
		conditions = append(conditions, fmt.Sprintf("Status IN (%s)", soqlStringList(filter.Statuses)))
	}
	if len(filter.ClassNames) > 0 {
		conditions = append(conditions, fmt.Sprintf("ApexClass.Name IN (%s)", soqlStringList(filter.ClassNames)))
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultAsyncApexJobLimit
	}

	var query strings.Builder
	query.WriteString("SELECT Id, JobType, Status, ExtendedStatus, ApexClass.Name, ApexClass.NamespacePrefix, MethodName, JobItemsProcessed, TotalJobItems, NumberOfErrors, CreatedDate, CompletedDate, CreatedBy.Name FROM AsyncApexJob")
	if len(conditions) > 0 {
		query.WriteString(" WHERE ")
		query.WriteString(strings.Join(conditions, " AND "))
	}
	fmt.Fprintf(&query, " ORDER BY CreatedDate DESC LIMIT %d", limit)
	return query.String()
}

type asyncApexJobRecord struct {
	Id             string
	JobType        string
	Status         string
	ExtendedStatus string
	ApexClass      *struct {
		Name            string
		NamespacePrefix string
	}
	MethodName        string
	JobItemsProcessed int
	TotalJobItems     int
	NumberOfErrors    int
	CreatedDate       string
	CompletedDate     string
	CreatedBy         *struct {
		Name string
	}
}

// AsyncApexJobs returns the jobs that AsyncApexJobQuery selects for filter.
// Jobs that are not Done are first, followed by jobs that are Done. Each
// group is ordered by CreatedDate from latest to earliest.
func (f *Force) AsyncApexJobs(filter AsyncApexJobFilter) ([]AsyncApexJob, error) {
	result, err := f.Query(AsyncApexJobQuery(filter))
	if err != nil {
		return nil, err
	}
	jobs := make([]AsyncApexJob, 0, len(result.Records))
	for _, record := range result.Records {
		job, err := asyncApexJobFromRecord(record)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		return !jobs[i].Done() && jobs[j].Done()
	})
	return jobs, nil
}

func asyncApexJobFromRecord(record ForceRecord) (AsyncApexJob, error) {
	encoded, err := json.Marshal(record)
	if err != nil {
		return AsyncApexJob{}, err
	}
	var r asyncApexJobRecord
	if err := json.Unmarshal(encoded, &r); err != nil {
		return AsyncApexJob{}, fmt.Errorf("failed to decode AsyncApexJob record: %w", err)
	}
	job := AsyncApexJob{
		Id:                r.Id,
		JobType:           r.JobType,
		Status:            r.Status,
		ExtendedStatus:    r.ExtendedStatus,
		MethodName:        r.MethodName,
		JobItemsProcessed: r.JobItemsProcessed,
		TotalJobItems:     r.TotalJobItems,
		NumberOfErrors:    r.NumberOfErrors,
	}
	if r.ApexClass != nil {
		job.ApexClassName = r.ApexClass.Name
		if r.ApexClass.NamespacePrefix != "" {
			job.ApexClassName = r.ApexClass.NamespacePrefix + "." + r.ApexClass.Name
		}
	}
	if r.CreatedBy != nil {
		job.CreatedByName = r.CreatedBy.Name
	}
	if job.CreatedDate, err = parseSalesforceDateTime(r.CreatedDate); err != nil {
		return AsyncApexJob{}, fmt.Errorf("failed to parse CreatedDate of job %s: %w", r.Id, err)
	}
	if job.CompletedDate, err = parseSalesforceDateTime(r.CompletedDate); err != nil {
		return AsyncApexJob{}, fmt.Errorf("failed to parse CompletedDate of job %s: %w", r.Id, err)
	}
	return job, nil
}

// parseSalesforceDateTime parses a REST API datetime such as
// "2026-01-02T03:04:05.000+0000". It returns the zero time for an empty
// string.
func parseSalesforceDateTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse("2006-01-02T15:04:05.000-0700", value)
	if err != nil {
		t, err = time.Parse(time.RFC3339, value)
	}
	return t, err
}

const (
	// MaxActiveBatchJobs is the default limit on the number of batch jobs
	// that are queued or active at the same time.
	MaxActiveBatchJobs = 5
	// MaxHoldingBatchJobs is the limit on the number of batch jobs with the
	// status Holding, which wait in the Apex flex queue.
	MaxHoldingBatchJobs = 100
)

// BatchQueueStatus counts the unfinished batch jobs in an org.
type BatchQueueStatus struct {
	// Active is the number of BatchApex jobs with the status Queued,
	// Preparing, or Processing. Salesforce moves a job from the flex queue
	// to the status Queued when Active is below MaxActiveBatchJobs.
	Active int
	// Holding is the number of BatchApex jobs with the status Holding.
	Holding int
	// PendingTokens is the number of ApexToken jobs with the status
	// Holding, Queued, Preparing, or Processing. Salesforce creates one
	// ApexToken job for every call to Database.executeBatch, and moves a
	// job out of the flex queue when it processes a token.
	PendingTokens int
}

const batchQueueStatusQuery = "SELECT JobType, Status, COUNT(Id) total FROM AsyncApexJob WHERE JobType IN ('BatchApex', 'ApexToken') AND Status IN ('Holding', 'Queued', 'Preparing', 'Processing') GROUP BY JobType, Status"

// GetBatchQueueStatus counts the unfinished BatchApex and ApexToken jobs in
// the org with one aggregate query.
func (f *Force) GetBatchQueueStatus() (BatchQueueStatus, error) {
	var status BatchQueueStatus
	result, err := f.Query(batchQueueStatusQuery)
	if err != nil {
		return status, err
	}
	for _, record := range result.Records {
		encoded, err := json.Marshal(record)
		if err != nil {
			return status, err
		}
		var group struct {
			JobType string
			Status  string
			Total   int `json:"total"`
		}
		if err := json.Unmarshal(encoded, &group); err != nil {
			return status, fmt.Errorf("failed to decode AsyncApexJob counts: %w", err)
		}
		switch {
		case group.JobType == "ApexToken":
			status.PendingTokens += group.Total
		case group.Status == "Holding":
			status.Holding += group.Total
		default:
			status.Active += group.Total
		}
	}
	return status, nil
}
