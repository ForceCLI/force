## force jobs list

List Apex jobs

### Synopsis

List Apex jobs

Print the jobs that "force jobs" shows, once, from the most recently
submitted.

```
force jobs list [flags]
```

### Examples

```

  force jobs list
  force jobs list --status Failed --format json
  force jobs list --all --limit 500

```

### Options

```
  -f, --format string   output format: csv, json, json-pretty, console (default "console")
  -h, --help            help for list
```

### Options inherited from parent commands

```
  -a, --account username    account username to use
  -A, --all                 include ApexToken jobs, BatchApexWorker jobs, and queued ScheduledApex jobs
  -V, --apiversion string   API version to use
  -c, --class name          name of Apex class to show jobs for
      --config string       config directory to use (default: .force)
  -n, --limit int           maximum number of jobs to show (default 100)
  -s, --status status       job status to show: Holding, Queued, Preparing, Processing, Completed, Failed, Aborted
  -t, --type type           job type to show: ApexToken, BatchApex, BatchApexWorker, Future, Queueable, ScheduledApex, SharingRecalculation, TestRequest, TestWorker
```

### SEE ALSO

* [force jobs](force_jobs.md)	 - Monitor Apex jobs

