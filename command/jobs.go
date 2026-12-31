package command

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ForceCLI/force/bubbles"
	. "github.com/ForceCLI/force/lib"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/crypto/ssh/terminal"
)

func init() {
	defaultOutputFormat := "console"
	if !terminal.IsTerminal(int(os.Stdout.Fd())) {
		defaultOutputFormat = "csv"
	}

	addJobFilterFlags(jobsCmd.PersistentFlags())
	jobsCmd.RegisterFlagCompletionFunc("type", fixedCompletions(AsyncApexJobTypes))
	jobsCmd.RegisterFlagCompletionFunc("status", fixedCompletions(AsyncApexJobStatuses))

	jobsCmd.Flags().DurationP("interval", "i", 5*time.Second, "time between refreshes")

	listJobsCmd.Flags().StringP("format", "f", defaultOutputFormat, "output format: csv, json, json-pretty, console")

	jobsCmd.AddCommand(listJobsCmd)
	RootCmd.AddCommand(jobsCmd)
}

func addJobFilterFlags(flags *pflag.FlagSet) {
	flags.StringSliceP("type", "t", nil, "job `type` to show: "+strings.Join(AsyncApexJobTypes, ", "))
	flags.StringSliceP("status", "s", nil, "job `status` to show: "+strings.Join(AsyncApexJobStatuses, ", "))
	flags.StringSliceP("class", "c", nil, "`name` of Apex class to show jobs for")
	flags.BoolP("all", "A", false, "include ApexToken jobs, BatchApexWorker jobs, and queued ScheduledApex jobs")
	flags.IntP("limit", "n", DefaultAsyncApexJobLimit, "maximum number of jobs to show")
}

func fixedCompletions(values []string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return values, cobra.ShellCompDirectiveNoFileComp
	}
}

var jobsCmd = &cobra.Command{
	Use:   "jobs",
	Short: "Monitor Apex jobs",
	Long: `Monitor Apex jobs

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
batch queue line. Use "force jobs list" to print the jobs once.`,
	Example: `
  force jobs
  force jobs --interval 30s
  force jobs --type BatchApex --type Queueable
  force jobs --status Processing,Queued,Failed
  force jobs --class AccountCleanupBatch
  force jobs list --status Failed --format json
`,
	Args:                  cobra.NoArgs,
	DisableFlagsInUseLine: false,
	RunE: func(cmd *cobra.Command, args []string) error {
		filter, err := jobFilter(cmd.Flags())
		if err != nil {
			return err
		}
		interval, _ := cmd.Flags().GetDuration("interval")
		if interval < time.Second {
			return fmt.Errorf("--interval must be at least 1s")
		}
		if !terminal.IsTerminal(int(os.Stdout.Fd())) {
			return fmt.Errorf("the job monitor needs a terminal; use \"force jobs list\" to print the jobs")
		}
		return monitorJobs(filter, interval)
	},
}

var listJobsCmd = &cobra.Command{
	Use:   "list",
	Short: "List Apex jobs",
	Long: `List Apex jobs

Print the jobs that "force jobs" shows, once, from the most recently
submitted.`,
	Example: `
  force jobs list
  force jobs list --status Failed --format json
  force jobs list --all --limit 500
`,
	Args:                  cobra.NoArgs,
	DisableFlagsInUseLine: false,
	RunE: func(cmd *cobra.Command, args []string) error {
		filter, err := jobFilter(cmd.Flags())
		if err != nil {
			return err
		}
		format, _ := cmd.Flags().GetString("format")
		listJobs(filter, format)
		return nil
	},
}

func listJobs(filter AsyncApexJobFilter, format string) {
	queryAll := false
	useTooling := false
	explain := false
	runQuery(AsyncApexJobQuery(filter), format, queryAll, useTooling, explain)
}

func jobFilter(flags *pflag.FlagSet) (AsyncApexJobFilter, error) {
	var filter AsyncApexJobFilter
	filter.JobTypes, _ = flags.GetStringSlice("type")
	filter.Statuses, _ = flags.GetStringSlice("status")
	filter.ClassNames, _ = flags.GetStringSlice("class")
	filter.IncludeAll, _ = flags.GetBool("all")
	filter.Limit, _ = flags.GetInt("limit")
	if filter.Limit < 1 {
		return filter, fmt.Errorf("--limit must be at least 1")
	}
	return filter, nil
}

func monitorJobs(filter AsyncApexJobFilter, interval time.Duration) error {
	org := ""
	if force.Credentials != nil && force.Credentials.UserInfo != nil {
		org = force.Credentials.UserInfo.UserName
	}
	model := bubbles.NewApexJobsModel(bubbles.ApexJobsConfig{
		Fetch: func() ([]AsyncApexJob, error) {
			return force.AsyncApexJobs(filter)
		},
		FetchQueue: force.GetBatchQueueStatus,
		Interval:   interval,
		Org:        org,
		Limit:      filter.Limit,
	})
	_, err := tea.NewProgram(model, tea.WithAltScreen()).Run()
	return err
}
