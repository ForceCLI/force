## force jobs

Monitor Apex jobs

### Synopsis

Monitor Apex jobs

Show the most recently submitted batch, queueable, future, scheduled, and
test jobs in the AsyncApexJob object, and query them again after every
interval. Jobs with the status Holding, Queued, Preparing, or Processing are
listed first. Jobs that completed, failed, or were aborted follow. Both
groups are ordered from the most recently submitted.

The ELAPSED column is the time from when a job was submitted to when it
finished, or to the current time for a job that has not finished. It is
empty for a finished job that Salesforce gives no completion date. The lines
below the table show the ID, dates, and error message of the selected job.
Use the arrow keys, PgUp and PgDn to select a job, r to refresh, and q to
quit.

The "Batch queue" line counts the unfinished batch jobs in the whole org,
whatever the filters are. Salesforce runs up to 5 batch jobs at a time
unless the org's limit has been changed, and holds up to 100 more in the
flex queue. The line shows the BatchApex jobs with the status Queued,
Preparing, or Processing as active, the BatchApex jobs with the status
Holding, and the ApexToken jobs that have not completed. Salesforce creates
an ApexToken job for every call to Database.executeBatch, and moves a job
out of the flex queue when it processes a token.

Three kinds of job are left out of the table unless --type or --all is used:
ApexToken jobs, BatchApexWorker jobs, which Salesforce creates for every
10,000 records a batch job processes, and ScheduledApex jobs with the status
Queued, which exist for every scheduled job that has a next run.

Every refresh makes two REST API requests: one for the table and one for the
batch queue line. Use "force jobs list" to print the jobs once.

```
force jobs [flags]
```

### Examples

```

  force jobs
  force jobs --interval 30s
  force jobs --type BatchApex --type Queueable
  force jobs --status Processing,Queued,Failed
  force jobs --class AccountCleanupBatch
  force jobs list --status Failed --format json

```

### Options

```
  -A, --all                 include ApexToken jobs, BatchApexWorker jobs, and queued ScheduledApex jobs
  -c, --class name          name of Apex class to show jobs for
  -h, --help                help for jobs
  -i, --interval duration   time between refreshes (default 5s)
  -n, --limit int           maximum number of jobs to show (default 100)
  -s, --status status       job status to show: Holding, Queued, Preparing, Processing, Completed, Failed, Aborted
  -t, --type type           job type to show: ApexToken, BatchApex, BatchApexWorker, Future, Queueable, ScheduledApex, SharingRecalculation, TestRequest, TestWorker
```

### Options inherited from parent commands

```
  -a, --account username    account username to use
  -V, --apiversion string   API version to use
      --config string       config directory to use (default: .force)
```

### SEE ALSO

* [force](force.md)	 - force CLI
* [force jobs list](force_jobs_list.md)	 - List Apex jobs

