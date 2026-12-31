package bubbles

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	force "github.com/ForceCLI/force/lib"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var apexJobsNow = time.Date(2026, 12, 31, 10, 5, 0, 0, time.UTC)

func sampleApexJobs() []force.AsyncApexJob {
	return []force.AsyncApexJob{
		{
			Id:                "707000000000001AAA",
			JobType:           "BatchApex",
			Status:            "Processing",
			ApexClassName:     "pkg.AccountCleanup",
			JobItemsProcessed: 12,
			TotalJobItems:     40,
			NumberOfErrors:    3,
			CreatedDate:       apexJobsNow.Add(-125 * time.Second),
			CreatedByName:     "Jane Doe",
		},
		{
			Id:            "707000000000002AAA",
			JobType:       "Queueable",
			Status:        "Queued",
			ApexClassName: "ReindexJob",
			CreatedDate:   apexJobsNow.Add(-4 * time.Second),
			CreatedByName: "Jane Doe",
		},
		{
			Id:             "707000000000003AAA",
			JobType:        "Future",
			Status:         "Failed",
			ExtendedStatus: "First error: Divide by 0",
			ApexClassName:  "Reindex",
			MethodName:     "later",
			NumberOfErrors: 1,
			CreatedDate:    time.Date(2026, 12, 30, 23, 0, 0, 0, time.UTC),
			CompletedDate:  time.Date(2026, 12, 30, 23, 0, 7, 0, time.UTC),
			CreatedByName:  "Integration User",
		},
	}
}

func manyApexJobs(n int) []force.AsyncApexJob {
	jobs := make([]force.AsyncApexJob, n)
	for i := range jobs {
		jobs[i] = force.AsyncApexJob{
			Id:             fmt.Sprintf("707%015d", i),
			JobType:        "Queueable",
			Status:         "Completed",
			ExtendedStatus: strings.Repeat("First error: Update failed. ", 20),
			ApexClassName:  fmt.Sprintf("OrderFulfillmentSynchronizationQueueable%d", i),
			CreatedDate:    apexJobsNow.Add(-time.Duration(i+10) * time.Minute),
			CompletedDate:  apexJobsNow.Add(-time.Duration(i) * time.Minute),
			CreatedByName:  "Integration User",
		}
	}
	return jobs
}

func updateApexJobs(t *testing.T, m ApexJobsModel, msg tea.Msg) (ApexJobsModel, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(msg)
	return updated.(ApexJobsModel), cmd
}

func pressApexJobsKeys(t *testing.T, m ApexJobsModel, keys ...tea.KeyMsg) ApexJobsModel {
	t.Helper()
	for _, key := range keys {
		m, _ = updateApexJobs(t, m, key)
	}
	return m
}

func runeKey(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

// loadedApexJobsModel returns a model that has received the terminal size,
// unless width is 0, and one successful fetch of jobs.
func loadedApexJobsModel(t *testing.T, width, height int, jobs []force.AsyncApexJob) ApexJobsModel {
	t.Helper()
	m := NewApexJobsModel(ApexJobsConfig{
		Fetch:    func() ([]force.AsyncApexJob, error) { return jobs, nil },
		Interval: 5 * time.Second,
		Org:      "user@example.com",
		Limit:    100,
		Now:      func() time.Time { return apexJobsNow },
		Location: time.UTC,
	})
	if width > 0 {
		m, _ = updateApexJobs(t, m, tea.WindowSizeMsg{Width: width, Height: height})
	}
	m, _ = updateApexJobs(t, m, ApexJobsMsg{Jobs: jobs})
	return m
}

func TestApexJobsViewShowsCountsRowsAndSelectedJob(t *testing.T) {
	m := loadedApexJobsModel(t, 140, 30, sampleApexJobs())
	view := m.View()
	for _, want := range []string{
		"Apex Jobs · user@example.com",
		"Refreshed 10:05:00 · every 5s · 3 jobs",
		"Queued 1 · Processing 1 · Failed 1",
		"STATUS",
		"SUBMITTED BY",
		"pkg.AccountCleanup",
		"12/40",
		"2m05s",
		"Reindex.later",
		"Dec 30 23:00",
		"707000000000001AAA · BatchApex · pkg.AccountCleanup",
		"Status: Processing · Batches processed: 12 of 40 · Failures: 3",
		"Submitted: 2026-12-31 10:02:55 by Jane Doe",
		"1/3",
		"q: quit",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Status Detail") {
		t.Errorf("view shows the status detail of a job that is not selected:\n%s", view)
	}
}

func TestApexJobsViewShowsDetailsOfJobSelectedWithArrowKeys(t *testing.T) {
	m := loadedApexJobsModel(t, 140, 30, sampleApexJobs())
	m = pressApexJobsKeys(t, m, tea.KeyMsg{Type: tea.KeyDown}, runeKey('j'))
	view := m.View()
	for _, want := range []string{
		"707000000000003AAA · Future · Reindex.later",
		"Status: Failed · Failures: 1",
		"Submitted: 2026-12-30 23:00:00 by Integration User · Completed: 2026-12-30 23:00:07",
		"Status Detail: First error: Divide by 0",
		"3/3",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}

	m = pressApexJobsKeys(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.cursor != 2 {
		t.Errorf("cursor after down on the last row = %d, want 2", m.cursor)
	}
	m = pressApexJobsKeys(t, m, runeKey('g'), tea.KeyMsg{Type: tea.KeyUp})
	if m.cursor != 0 {
		t.Errorf("cursor after up on the first row = %d, want 0", m.cursor)
	}
}

func TestApexJobsViewFitsTerminalWithManyJobs(t *testing.T) {
	const width, height = 100, 30
	m := loadedApexJobsModel(t, width, height, manyApexJobs(300))
	view := m.View()
	if got := lipgloss.Height(view); got > height {
		t.Errorf("view is %d lines, want at most %d:\n%s", got, height, view)
	}
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > width {
			t.Errorf("line is %d columns wide, want at most %d: %q", w, width, line)
		}
	}
	for _, want := range []string{"first 300 jobs, more may match", "Completed 300", "Status Detail: First error", "1/300"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	// ExtendedStatus is 560 characters, which wraps to more than three
	// lines of 100 columns.
	if got := strings.Count(view, "…"); got == 0 {
		t.Errorf("view does not mark the truncated status detail:\n%s", view)
	}
}

func TestApexJobsViewScrollsToSelectedJob(t *testing.T) {
	m := loadedApexJobsModel(t, 100, 30, manyApexJobs(300))
	rows := m.visibleRows()
	if rows < 5 || rows > 30 {
		t.Fatalf("visibleRows = %d", rows)
	}

	m = pressApexJobsKeys(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	if m.cursor != rows-1 || m.offset != 0 {
		t.Errorf("after page down: cursor = %d, offset = %d; want %d, 0", m.cursor, m.offset, rows-1)
	}
	m = pressApexJobsKeys(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.cursor != rows || m.offset != 1 {
		t.Errorf("after down below the last row shown: cursor = %d, offset = %d; want %d, 1", m.cursor, m.offset, rows)
	}

	m = pressApexJobsKeys(t, m, runeKey('G'))
	view := m.View()
	if !strings.Contains(view, "Queueable299") || !strings.Contains(view, "300/300") {
		t.Errorf("view after G does not show the last job:\n%s", view)
	}
	if strings.Contains(view, "Queueable0 ") {
		t.Errorf("view after G still shows the first job:\n%s", view)
	}
	if got := lipgloss.Height(view); got > 30 {
		t.Errorf("view after G is %d lines, want at most 30", got)
	}
}

func TestApexJobsViewDropsColumnsAndDetailsInSmallTerminal(t *testing.T) {
	m := loadedApexJobsModel(t, 60, 12, sampleApexJobs())
	view := m.View()
	for _, want := range []string{"STATUS", "APEX CLASS", "BATCHES", "pkg.AccountCleanup", "12/40", "q: quit"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	for _, unwanted := range []string{"SUBMITTED BY", "ELAPSED", "TYPE", "707000000000001AAA"} {
		if strings.Contains(view, unwanted) {
			t.Errorf("view should not show %q:\n%s", unwanted, view)
		}
	}
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > 60 {
			t.Errorf("line is %d columns wide, want at most 60: %q", w, line)
		}
	}
	if got := lipgloss.Height(view); got > 12 {
		t.Errorf("view is %d lines, want at most 12:\n%s", got, view)
	}
}

func TestApexJobsRefreshKeepsSelectionOnSameJob(t *testing.T) {
	jobs := sampleApexJobs()
	m := loadedApexJobsModel(t, 140, 30, jobs)
	m = pressApexJobsKeys(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.jobs[m.cursor].Id != "707000000000002AAA" {
		t.Fatalf("selected job = %s", m.jobs[m.cursor].Id)
	}

	newest := force.AsyncApexJob{Id: "707000000000009AAA", JobType: "Queueable", Status: "Queued", CreatedDate: apexJobsNow}
	refreshed := append([]force.AsyncApexJob{newest}, jobs...)
	m, _ = updateApexJobs(t, m, ApexJobsMsg{Jobs: refreshed})
	if m.jobs[m.cursor].Id != "707000000000002AAA" {
		t.Errorf("selected job after refresh = %s, want 707000000000002AAA", m.jobs[m.cursor].Id)
	}

	// The selected job is no longer returned: the cursor stays on its row.
	m, _ = updateApexJobs(t, m, ApexJobsMsg{Jobs: []force.AsyncApexJob{newest, jobs[0]}})
	if m.cursor != 1 {
		t.Errorf("cursor after the selected job is gone = %d, want 1", m.cursor)
	}
}

func TestApexJobsRefreshKeepsSelectionOnFirstRow(t *testing.T) {
	jobs := sampleApexJobs()
	m := loadedApexJobsModel(t, 140, 30, jobs)
	newest := force.AsyncApexJob{Id: "707000000000009AAA", JobType: "Queueable", Status: "Queued", CreatedDate: apexJobsNow}
	m, _ = updateApexJobs(t, m, ApexJobsMsg{Jobs: append([]force.AsyncApexJob{newest}, jobs...)})
	if m.cursor != 0 || m.jobs[m.cursor].Id != newest.Id {
		t.Errorf("cursor = %d on job %s, want the first row", m.cursor, m.jobs[m.cursor].Id)
	}
}

func TestApexJobsFailedRefreshKeepsJobsAndShowsError(t *testing.T) {
	m := loadedApexJobsModel(t, 140, 30, sampleApexJobs())
	m, cmd := updateApexJobs(t, m, ApexJobsMsg{Err: errors.New("INVALID_SESSION_ID:\nSession expired or invalid")})
	if cmd == nil {
		t.Errorf("a failed refresh does not schedule the next one")
	}
	view := m.View()
	for _, want := range []string{"Refresh failed: INVALID_SESSION_ID: Session expired or invalid", "pkg.AccountCleanup", "3 jobs"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}

	m, _ = updateApexJobs(t, m, ApexJobsMsg{Jobs: sampleApexJobs()})
	if strings.Contains(m.View(), "Refresh failed") {
		t.Errorf("view still shows the error after a successful refresh:\n%s", m.View())
	}
}

func TestApexJobsViewBeforeFirstFetch(t *testing.T) {
	m := NewApexJobsModel(ApexJobsConfig{
		Fetch:    func() ([]force.AsyncApexJob, error) { return nil, nil },
		Interval: 5 * time.Second,
	})
	m, _ = updateApexJobs(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if view := m.View(); !strings.Contains(view, "Loading jobs") {
		t.Errorf("view missing the loading status:\n%s", view)
	}
	m, _ = updateApexJobs(t, m, ApexJobsMsg{})
	if view := m.View(); !strings.Contains(view, "No jobs match.") || !strings.Contains(view, "0 jobs") {
		t.Errorf("view missing the empty status:\n%s", view)
	}
}

func TestApexJobsFetchesOnInitAndAfterEachInterval(t *testing.T) {
	fetches := 0
	m := NewApexJobsModel(ApexJobsConfig{
		Fetch: func() ([]force.AsyncApexJob, error) {
			fetches++
			return sampleApexJobs(), nil
		},
		Interval: time.Millisecond,
	})

	msg := m.Init()()
	if _, ok := msg.(ApexJobsMsg); !ok || fetches != 1 {
		t.Fatalf("Init returned %T after %d fetches", msg, fetches)
	}
	m, tick := updateApexJobs(t, m, msg)
	if m.loading || len(m.jobs) != 3 {
		t.Fatalf("after the first fetch: loading = %v, jobs = %d", m.loading, len(m.jobs))
	}

	tickMsg := tick()
	m, fetch := updateApexJobs(t, m, tickMsg)
	if fetch == nil || !m.loading {
		t.Fatalf("the tick did not start a fetch")
	}
	if _, ok := fetch().(ApexJobsMsg); !ok || fetches != 2 {
		t.Errorf("fetches after the tick = %d, want 2", fetches)
	}

	// A second copy of the same tick arrives while the fetch is running.
	if _, cmd := updateApexJobs(t, m, tickMsg); cmd != nil {
		t.Errorf("a tick during a fetch started another fetch")
	}
}

func TestApexJobsManualRefreshReplacesScheduledRefresh(t *testing.T) {
	m := loadedApexJobsModel(t, 140, 30, sampleApexJobs())
	m, tick := updateApexJobs(t, m, ApexJobsMsg{Jobs: sampleApexJobs()})
	if tick == nil {
		t.Fatalf("a fetch result did not schedule a tick")
	}
	pending := apexJobsTickMsg{seq: m.tickSeq}

	m, fetch := updateApexJobs(t, m, runeKey('r'))
	if fetch == nil || !m.loading {
		t.Fatalf("r did not start a fetch")
	}
	if _, again := updateApexJobs(t, m, runeKey('r')); again != nil {
		t.Errorf("r during a fetch started another fetch")
	}

	m, _ = updateApexJobs(t, m, fetch())
	if m.loading {
		t.Fatalf("still loading after the fetch result")
	}
	// The tick scheduled before the manual refresh arrives after it.
	if _, cmd := updateApexJobs(t, m, pending); cmd != nil {
		t.Errorf("the tick scheduled before a manual refresh started a fetch")
	}
	if _, cmd := updateApexJobs(t, m, apexJobsTickMsg{seq: m.tickSeq}); cmd == nil {
		t.Errorf("the tick scheduled after the manual refresh did not start a fetch")
	}
}

func TestApexJobsQuitKeys(t *testing.T) {
	m := loadedApexJobsModel(t, 140, 30, sampleApexJobs())
	for _, key := range []tea.KeyMsg{runeKey('q'), {Type: tea.KeyCtrlC}} {
		_, cmd := updateApexJobs(t, m, key)
		if cmd == nil {
			t.Fatalf("%s returned no command", key)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("%s did not quit", key)
		}
	}
}

func TestFormatJobDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{-3 * time.Second, "0s"},
		{0, "0s"},
		{59 * time.Second, "59s"},
		{60 * time.Second, "1m00s"},
		{59*time.Minute + 59*time.Second, "59m59s"},
		{time.Hour, "1h00m"},
		{23*time.Hour + 59*time.Minute, "23h59m"},
		{24 * time.Hour, "1d00h"},
		{92*24*time.Hour + 5*time.Hour, "92d05h"},
	}
	for _, tt := range tests {
		if got := formatJobDuration(tt.d); got != tt.want {
			t.Errorf("formatJobDuration(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestApexJobsSubmittedAndElapsedColumns(t *testing.T) {
	m := loadedApexJobsModel(t, 0, 0, nil)
	tests := []struct {
		name          string
		job           force.AsyncApexJob
		wantSubmitted string
		wantElapsed   string
	}{
		{
			name:          "unfinished job submitted today",
			job:           force.AsyncApexJob{Status: "Processing", CreatedDate: apexJobsNow.Add(-90 * time.Minute)},
			wantSubmitted: "08:35:00",
			wantElapsed:   "1h30m",
		},
		{
			name: "finished job submitted earlier this year",
			job: force.AsyncApexJob{
				Status:        "Completed",
				CreatedDate:   time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
				CompletedDate: time.Date(2026, 3, 4, 5, 6, 49, 0, time.UTC),
			},
			wantSubmitted: "Mar 04 05:06",
			wantElapsed:   "42s",
		},
		{
			name:          "queued job submitted in an earlier year",
			job:           force.AsyncApexJob{Status: "Queued", CreatedDate: time.Date(2025, 12, 31, 10, 5, 0, 0, time.UTC)},
			wantSubmitted: "2025-12-31",
			wantElapsed:   "365d00h",
		},
		{
			name:          "aborted job without a completed date",
			job:           force.AsyncApexJob{Status: "Aborted", CreatedDate: apexJobsNow.Add(-time.Hour)},
			wantSubmitted: "09:05:00",
			wantElapsed:   "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := m.submitted(tt.job); got != tt.wantSubmitted {
				t.Errorf("submitted = %q, want %q", got, tt.wantSubmitted)
			}
			if got := m.elapsed(tt.job); got != tt.wantElapsed {
				t.Errorf("elapsed = %q, want %q", got, tt.wantElapsed)
			}
		})
	}
}

func TestApexJobsViewShowsBatchQueueCounts(t *testing.T) {
	queue := force.BatchQueueStatus{Active: 5, Holding: 12, PendingTokens: 1}
	var queueErr error
	fetches := 0
	m := NewApexJobsModel(ApexJobsConfig{
		Fetch: func() ([]force.AsyncApexJob, error) { return sampleApexJobs(), nil },
		FetchQueue: func() (force.BatchQueueStatus, error) {
			fetches++
			return queue, queueErr
		},
		Interval: 5 * time.Second,
		Now:      func() time.Time { return apexJobsNow },
		Location: time.UTC,
	})
	m, _ = updateApexJobs(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	if view := m.View(); strings.Contains(view, "Batch queue") {
		t.Errorf("view shows the batch queue before the first fetch:\n%s", view)
	}

	m, _ = updateApexJobs(t, m, m.Init()())
	if fetches != 1 {
		t.Fatalf("FetchQueue calls = %d, want 1", fetches)
	}
	view := m.View()
	if want := "Batch queue: 5 of 5 active · 12 of 100 holding in flex queue · 1 token pending"; !strings.Contains(view, want) {
		t.Errorf("view missing %q:\n%s", want, view)
	}
	if got := lipgloss.Height(view); got > 30 {
		t.Errorf("view is %d lines, want at most 30", got)
	}

	queue = force.BatchQueueStatus{}
	m, _ = updateApexJobs(t, m, m.fetch())
	if want := "Batch queue: 0 of 5 active · 0 of 100 holding in flex queue · 0 tokens pending"; !strings.Contains(m.View(), want) {
		t.Errorf("view missing %q:\n%s", want, m.View())
	}

	queueErr = errors.New("MALFORMED_QUERY:\nfield 'JobType' can not be grouped")
	m, _ = updateApexJobs(t, m, m.fetch())
	view = m.View()
	for _, want := range []string{"Batch queue: MALFORMED_QUERY: field 'JobType' can not be grouped", "pkg.AccountCleanup"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Refresh failed") {
		t.Errorf("a failed queue fetch is reported as a failed job fetch:\n%s", view)
	}
}

func TestApexJobsViewHasNoBatchQueueLineWithoutFetchQueue(t *testing.T) {
	m := loadedApexJobsModel(t, 140, 30, sampleApexJobs())
	if view := m.View(); strings.Contains(view, "Batch queue") {
		t.Errorf("view shows a batch queue line:\n%s", view)
	}
}
