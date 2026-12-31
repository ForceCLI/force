package bubbles

import (
	"fmt"
	"strings"
	"time"

	force "github.com/ForceCLI/force/lib"
	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	jobRunningStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#89D5C9"))
	jobCompletedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#A8CC8C"))
	jobWarningStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#DBAB79"))
	jobAbortedStyle   = jobWarningStyle
	jobPlainStyle     = lipgloss.NewStyle()
	jobColumnStyle    = lipgloss.NewStyle().Bold(true).Underline(true)
)

const (
	// jobBarWidth is the width of the progress bar in the BATCHES column.
	jobBarWidth = 10
	// jobDetailHeight is the number of lines in the pane that describes the
	// selected job: three lines of fields and up to three lines of
	// ExtendedStatus.
	jobDetailHeight       = 6
	jobDetailStatusLines  = 3
	jobColumnGap          = 2
	jobCursorWidth        = 2
	jobMinClassWidth      = 16
	jobMinRowsWithDetails = 3
)

// ApexJobsConfig configures a ApexJobsModel.
type ApexJobsConfig struct {
	// Fetch returns the jobs to show, in display order.
	Fetch func() ([]force.AsyncApexJob, error)
	// FetchQueue returns the org's counts of unfinished batch jobs for the
	// batch queue line of the header. The header has no such line when
	// FetchQueue is nil.
	FetchQueue func() (force.BatchQueueStatus, error)
	// Interval is the time between the end of one fetch and the start of
	// the next.
	Interval time.Duration
	// Org is shown in the header, e.g. the username of the session.
	Org string
	// Limit is the maximum number of jobs Fetch returns. When Fetch returns
	// that many, the header says that there may be more.
	Limit int
	// Now returns the current time. It defaults to time.Now.
	Now func() time.Time
	// Location is the time zone that dates are shown in. It defaults to
	// time.Local.
	Location *time.Location
}

// ApexJobsMsg carries the result of a fetch to a ApexJobsModel.
type ApexJobsMsg struct {
	Jobs []force.AsyncApexJob
	Err  error
	// Queue is nil when ApexJobsConfig.FetchQueue is nil or failed.
	Queue    *force.BatchQueueStatus
	QueueErr error
}

type apexJobsTickMsg struct {
	seq int
}

// ApexJobsModel is a monitor for the Apex job queue. It shows a summary of job
// counts by status, a table of jobs with one selected row, and a pane with
// the fields of the selected job. It fetches the jobs again after every
// ApexJobsConfig.Interval.
type ApexJobsModel struct {
	config ApexJobsConfig
	jobs   []force.AsyncApexJob
	// cursor is the index in jobs of the selected job.
	cursor int
	// offset is the index in jobs of the first row shown.
	offset int
	// err is the error from the most recent fetch, or nil if it succeeded.
	err error
	// queue is the result of the most recent FetchQueue that succeeded.
	queue *force.BatchQueueStatus
	// queueErr is the error from the most recent FetchQueue, or nil if it
	// succeeded.
	queueErr  error
	loading   bool
	loaded    bool
	refreshed time.Time
	// tickSeq is the seq of the only apexJobsTickMsg that starts a fetch.
	// Update increments it whenever a fetch starts or ends, so that a tick
	// scheduled before a manual refresh does not start a second fetch.
	tickSeq int
	width   int
	height  int
	bar     progress.Model
}

func NewApexJobsModel(config ApexJobsConfig) ApexJobsModel {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Location == nil {
		config.Location = time.Local
	}
	return ApexJobsModel{
		config:  config,
		loading: true,
		bar:     progress.New(progress.WithDefaultGradient(), progress.WithoutPercentage(), progress.WithWidth(jobBarWidth)),
	}
}

func (m ApexJobsModel) Init() tea.Cmd {
	return m.fetch
}

func (m ApexJobsModel) fetch() tea.Msg {
	var msg ApexJobsMsg
	msg.Jobs, msg.Err = m.config.Fetch()
	if m.config.FetchQueue != nil {
		queue, err := m.config.FetchQueue()
		if err == nil {
			msg.Queue = &queue
		}
		msg.QueueErr = err
	}
	return msg
}

func (m ApexJobsModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.scrollToCursor()
		return m, nil
	case ApexJobsMsg:
		m.loading = false
		m.err = msg.Err
		if msg.Err == nil {
			m.setJobs(msg.Jobs)
			m.loaded = true
			m.refreshed = m.config.Now()
		}
		if msg.Queue != nil {
			m.queue = msg.Queue
		}
		m.queueErr = msg.QueueErr
		m.tickSeq++
		seq := m.tickSeq
		return m, tea.Tick(m.config.Interval, func(time.Time) tea.Msg {
			return apexJobsTickMsg{seq: seq}
		})
	case apexJobsTickMsg:
		if msg.seq != m.tickSeq || m.loading {
			return m, nil
		}
		return m.startFetch()
	case tea.KeyMsg:
		return m.handleKey(msg.String())
	case QuitMsg:
		return m, tea.Quit
	}
	return m, nil
}

func (m ApexJobsModel) startFetch() (tea.Model, tea.Cmd) {
	m.loading = true
	m.tickSeq++
	return m, m.fetch
}

func (m ApexJobsModel) handleKey(key string) (tea.Model, tea.Cmd) {
	page := max(m.visibleRows()-1, 1)
	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "r":
		if m.loading {
			return m, nil
		}
		return m.startFetch()
	case "up", "k":
		m.cursor--
	case "down", "j":
		m.cursor++
	case "pgup", "ctrl+u":
		m.cursor -= page
	case "pgdown", "ctrl+d":
		m.cursor += page
	case "g", "home":
		m.cursor = 0
	case "G", "end":
		m.cursor = len(m.jobs) - 1
	}
	m.scrollToCursor()
	return m, nil
}

// setJobs replaces the jobs. When a job below the first row is selected,
// the selection stays on the job with that ID if the new list has it. When
// the first row is selected, the selection stays on the first row, so that
// the view continues to show the start of the list.
func (m *ApexJobsModel) setJobs(jobs []force.AsyncApexJob) {
	if m.cursor > 0 && m.cursor < len(m.jobs) {
		selected := m.jobs[m.cursor].Id
		for i, job := range jobs {
			if job.Id == selected {
				m.cursor = i
				break
			}
		}
	}
	m.jobs = jobs
	m.scrollToCursor()
}

// scrollToCursor limits cursor to the indexes of jobs, then changes offset
// by the smallest amount that puts the selected row among the rows shown.
func (m *ApexJobsModel) scrollToCursor() {
	m.cursor = max(min(m.cursor, len(m.jobs)-1), 0)
	rows := m.visibleRows()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+rows {
		m.offset = m.cursor - rows + 1
	}
	m.offset = max(min(m.offset, len(m.jobs)-rows), 0)
}

// showDetails reports whether the terminal is tall enough for the detail
// pane and jobMinRowsWithDetails rows of the table.
func (m ApexJobsModel) showDetails() bool {
	return m.height == 0 || m.rowsFor(true) >= jobMinRowsWithDetails
}

// rowsFor returns the number of table rows that fit in the terminal height
// with or without the detail pane.
func (m ApexJobsModel) rowsFor(details bool) int {
	// A blank line follows the header and another follows the table. The
	// table has one line of column titles.
	used := lipgloss.Height(m.headerView()) + 1 + 1 + 1 + lipgloss.Height(m.footerView())
	if details {
		// A blank line follows the detail pane.
		used += jobDetailHeight + 1
	}
	return m.height - used
}

// visibleRows returns the number of jobs the table shows at once. Before
// the terminal size is known, the table shows every job.
func (m ApexJobsModel) visibleRows() int {
	if m.height == 0 {
		return max(len(m.jobs), 1)
	}
	return max(m.rowsFor(m.showDetails()), 1)
}

func apexJobStatusStyle(status string) lipgloss.Style {
	switch status {
	case "Preparing", "Processing":
		return jobRunningStyle
	case "Completed":
		return jobCompletedStyle
	case "Failed":
		return failureStyle
	case "Aborted":
		return jobAbortedStyle
	}
	return jobPlainStyle
}

func jobClassName(job force.AsyncApexJob) string {
	if job.MethodName == "" {
		return job.ApexClassName
	}
	return job.ApexClassName + "." + job.MethodName
}

func jobBatches(job force.AsyncApexJob) string {
	if job.TotalJobItems == 0 {
		return ""
	}
	return fmt.Sprintf("%d/%d", job.JobItemsProcessed, job.TotalJobItems)
}

func jobFailures(job force.AsyncApexJob) string {
	if job.NumberOfErrors == 0 {
		return ""
	}
	return fmt.Sprint(job.NumberOfErrors)
}

// submitted formats a job's CreatedDate: the time alone when the date is
// today, the month and day when the year is the current year, and the full
// date otherwise.
func (m ApexJobsModel) submitted(job force.AsyncApexJob) string {
	if job.CreatedDate.IsZero() {
		return ""
	}
	created := job.CreatedDate.In(m.config.Location)
	now := m.config.Now().In(m.config.Location)
	switch {
	case created.Year() == now.Year() && created.YearDay() == now.YearDay():
		return created.Format("15:04:05")
	case created.Year() == now.Year():
		return created.Format("Jan 02 15:04")
	}
	return created.Format("2006-01-02")
}

// elapsed returns the time from a job's CreatedDate to its CompletedDate,
// or to the current time for a job that has not finished.
func (m ApexJobsModel) elapsed(job force.AsyncApexJob) string {
	if job.CreatedDate.IsZero() {
		return ""
	}
	end := job.CompletedDate
	if end.IsZero() {
		if job.Done() {
			return ""
		}
		end = m.config.Now()
	}
	return formatJobDuration(end.Sub(job.CreatedDate))
}

func formatJobDuration(d time.Duration) string {
	seconds := max(int(d.Round(time.Second)/time.Second), 0)
	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds", seconds)
	case seconds < 60*60:
		return fmt.Sprintf("%dm%02ds", seconds/60, seconds%60)
	case seconds < 24*60*60:
		return fmt.Sprintf("%dh%02dm", seconds/3600, seconds%3600/60)
	}
	return fmt.Sprintf("%dd%02dh", seconds/86400, seconds%86400/3600)
}

// fitRight truncates s to width columns and pads it on the left with spaces
// to width.
func fitRight(s string, width int) string {
	s = runewidth.Truncate(s, width, "…")
	return strings.Repeat(" ", max(width-runewidth.StringWidth(s), 0)) + s
}

// fitColumn truncates s to the column's width and pads it on the side
// opposite to the column's alignment.
func (c jobColumn) fitColumn(s string) string {
	if c.alignRight {
		return fitRight(s, c.width)
	}
	return fit(s, c.width)
}

type jobColumn struct {
	title      string
	alignRight bool
	// maxWidth limits the width taken from the column's values. Zero means
	// no limit.
	maxWidth int
	text     func(force.AsyncApexJob) string
	style    func(force.AsyncApexJob) lipgloss.Style
	// bar puts a progress bar before the text of jobs that have batches.
	bar bool
	// flexible marks the column that shrinks when the table is wider than
	// the terminal.
	flexible bool
	// dropOrder is the order in which columns are removed when the table
	// is wider than the terminal. Columns with dropOrder 0 always stay.
	dropOrder int
	width     int
}

func plainJobStyle(force.AsyncApexJob) lipgloss.Style {
	return jobPlainStyle
}

func (m ApexJobsModel) allColumns() []jobColumn {
	return []jobColumn{
		{title: "STATUS", text: func(j force.AsyncApexJob) string { return j.Status }, style: func(j force.AsyncApexJob) lipgloss.Style { return apexJobStatusStyle(j.Status) }},
		{title: "TYPE", text: func(j force.AsyncApexJob) string { return j.JobType }, style: plainJobStyle, dropOrder: 3},
		{title: "APEX CLASS", text: jobClassName, style: plainJobStyle, flexible: true},
		{title: "BATCHES", text: jobBatches, style: plainJobStyle, bar: true},
		{title: "FAILURES", alignRight: true, text: jobFailures, style: func(force.AsyncApexJob) lipgloss.Style { return failureStyle }, dropOrder: 4},
		{title: "SUBMITTED", text: m.submitted, style: plainJobStyle, dropOrder: 5},
		{title: "ELAPSED", alignRight: true, text: m.elapsed, style: plainJobStyle, dropOrder: 2},
		{title: "SUBMITTED BY", maxWidth: 24, text: func(j force.AsyncApexJob) string { return j.CreatedByName }, style: plainJobStyle, dropOrder: 1},
	}
}

func tableWidth(columns []jobColumn) int {
	width := jobCursorWidth
	for i, column := range columns {
		if i > 0 {
			width += jobColumnGap
		}
		width += column.width
	}
	return width
}

// columns returns the columns of the table with their widths. Each column
// is as wide as its title or its widest value. When the table is wider than
// the terminal, columns are removed in dropOrder, and then the flexible
// column shrinks to no less than jobMinClassWidth.
func (m ApexJobsModel) columns() []jobColumn {
	columns := m.allColumns()
	for i := range columns {
		column := &columns[i]
		column.width = runewidth.StringWidth(column.title)
		for _, job := range m.jobs {
			width := runewidth.StringWidth(column.text(job))
			if column.bar && width > 0 {
				width += jobBarWidth + 1
			}
			column.width = max(column.width, width)
		}
		if column.maxWidth > 0 {
			column.width = min(column.width, column.maxWidth)
		}
	}
	if m.width == 0 {
		return columns
	}
	shrink := func() bool {
		over := tableWidth(columns) - m.width
		if over <= 0 {
			return true
		}
		for i := range columns {
			if columns[i].flexible && columns[i].width-over >= jobMinClassWidth {
				columns[i].width -= over
				return true
			}
		}
		return false
	}
	for !shrink() {
		drop := -1
		for i, column := range columns {
			if column.dropOrder > 0 && (drop < 0 || column.dropOrder < columns[drop].dropOrder) {
				drop = i
			}
		}
		if drop < 0 {
			for i := range columns {
				if columns[i].flexible {
					columns[i].width = min(columns[i].width, jobMinClassWidth)
				}
			}
			break
		}
		columns = append(columns[:drop], columns[drop+1:]...)
	}
	return columns
}

func (m ApexJobsModel) headerView() string {
	title := "Apex Jobs"
	if m.config.Org != "" {
		title += " · " + m.config.Org
	}
	lines := []string{headerStyle.Render(title)}

	var status []string
	switch {
	case !m.loaded && m.loading:
		status = append(status, "Loading jobs")
	case !m.loaded:
		status = append(status, "No jobs loaded")
	default:
		status = append(status, "Refreshed "+m.refreshed.In(m.config.Location).Format("15:04:05"))
	}
	status = append(status, fmt.Sprintf("every %s", m.config.Interval))
	if m.loaded {
		count := fmt.Sprintf("%d jobs", len(m.jobs))
		if len(m.jobs) == 1 {
			count = "1 job"
		}
		if m.config.Limit > 0 && len(m.jobs) >= m.config.Limit {
			count = fmt.Sprintf("first %d jobs, more may match", len(m.jobs))
		}
		status = append(status, count)
	}
	lines = append(lines, infoStyle.Render(strings.Join(status, " · ")))

	counts := map[string]int{}
	for _, job := range m.jobs {
		counts[job.Status]++
	}
	var summary []string
	for _, status := range force.AsyncApexJobStatuses {
		if counts[status] > 0 {
			summary = append(summary, apexJobStatusStyle(status).Render(fmt.Sprintf("%s %d", status, counts[status])))
		}
	}
	lines = append(lines, strings.Join(summary, " · "))
	if m.config.FetchQueue != nil {
		lines = append(lines, m.queueView())
	}

	if m.err != nil {
		message := strings.Join(strings.Fields(m.err.Error()), " ")
		lines = append(lines, failureStyle.Render("Refresh failed: "+message))
	}
	return m.clip(lines)
}

// queueView is the header line with the org's counts of unfinished batch
// jobs. A count is in jobWarningStyle when batch jobs are waiting on it:
// the active jobs when they are at the limit, and the holding jobs and
// pending tokens when there are any.
func (m ApexJobsModel) queueView() string {
	const label = "Batch queue: "
	if m.queueErr != nil {
		message := strings.Join(strings.Fields(m.queueErr.Error()), " ")
		return failureStyle.Render(label + message)
	}
	if m.queue == nil {
		return ""
	}
	activeStyle := jobPlainStyle
	switch {
	case m.queue.Active >= force.MaxActiveBatchJobs:
		activeStyle = jobWarningStyle
	case m.queue.Active > 0:
		activeStyle = jobRunningStyle
	}
	waitingStyle := func(count int) lipgloss.Style {
		if count > 0 {
			return jobWarningStyle
		}
		return jobPlainStyle
	}
	tokens := fmt.Sprintf("%d tokens pending", m.queue.PendingTokens)
	if m.queue.PendingTokens == 1 {
		tokens = "1 token pending"
	}
	return label + strings.Join([]string{
		activeStyle.Render(fmt.Sprintf("%d of %d active", m.queue.Active, force.MaxActiveBatchJobs)),
		waitingStyle(m.queue.Holding).Render(fmt.Sprintf("%d of %d holding in flex queue", m.queue.Holding, force.MaxHoldingBatchJobs)),
		waitingStyle(m.queue.PendingTokens).Render(tokens),
	}, " · ")
}

func (m ApexJobsModel) tableView() string {
	if len(m.jobs) == 0 {
		if !m.loaded {
			return ""
		}
		return infoStyle.Render("No jobs match.")
	}
	columns := m.columns()
	gap := strings.Repeat(" ", jobColumnGap)

	titles := make([]string, len(columns))
	for i, column := range columns {
		titles[i] = jobColumnStyle.Render(column.fitColumn(column.title))
	}
	lines := []string{strings.Repeat(" ", jobCursorWidth) + strings.Join(titles, gap)}

	end := min(m.offset+m.visibleRows(), len(m.jobs))
	for i := m.offset; i < end; i++ {
		job := m.jobs[i]
		selected := i == m.cursor
		cells := make([]string, len(columns))
		for c, column := range columns {
			style := column.style(job)
			if selected {
				style = style.Copy().Bold(true)
			}
			text := column.text(job)
			if column.bar && text != "" && column.width > jobBarWidth {
				percent := float64(job.JobItemsProcessed) / float64(job.TotalJobItems)
				cells[c] = m.bar.ViewAs(min(max(percent, 0), 1)) + " " + style.Render(fit(text, column.width-jobBarWidth-1))
				continue
			}
			cells[c] = style.Render(column.fitColumn(text))
		}
		cursor := strings.Repeat(" ", jobCursorWidth)
		if selected {
			cursor = currentStyle.Render(fit(">", jobCursorWidth))
		}
		lines = append(lines, cursor+strings.Join(cells, gap))
	}
	return m.clip(lines)
}

// detailView describes the selected job in jobDetailHeight lines.
func (m ApexJobsModel) detailView() string {
	lines := make([]string, 0, jobDetailHeight)
	if m.cursor < len(m.jobs) {
		job := m.jobs[m.cursor]
		heading := []string{job.Id, job.JobType}
		if name := jobClassName(job); name != "" {
			heading = append(heading, name)
		}
		lines = append(lines, detailStyle.Render(strings.Join(heading, " · ")))

		state := []string{apexJobStatusStyle(job.Status).Render("Status: " + job.Status)}
		if job.TotalJobItems > 0 {
			state = append(state, fmt.Sprintf("Batches processed: %d of %d", job.JobItemsProcessed, job.TotalJobItems))
		}
		if job.NumberOfErrors > 0 {
			state = append(state, failureStyle.Render(fmt.Sprintf("Failures: %d", job.NumberOfErrors)))
		}
		lines = append(lines, strings.Join(state, " · "))

		const dateFormat = "2006-01-02 15:04:05"
		var dates []string
		if !job.CreatedDate.IsZero() {
			submitted := "Submitted: " + job.CreatedDate.In(m.config.Location).Format(dateFormat)
			if job.CreatedByName != "" {
				submitted += " by " + job.CreatedByName
			}
			dates = append(dates, submitted)
		}
		if !job.CompletedDate.IsZero() {
			dates = append(dates, "Completed: "+job.CompletedDate.In(m.config.Location).Format(dateFormat))
		}
		lines = append(lines, strings.Join(dates, " · "))

		if job.ExtendedStatus != "" {
			lines = append(lines, m.wrapStatusDetail("Status Detail: "+job.ExtendedStatus)...)
		}
	}
	lines = m.clipLines(lines)
	for len(lines) < jobDetailHeight {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// wrapStatusDetail wraps text to the terminal width and keeps the first
// jobDetailStatusLines lines. When it removes lines, it ends the last line
// it keeps with an ellipsis.
func (m ApexJobsModel) wrapStatusDetail(text string) []string {
	text = strings.Join(strings.Fields(text), " ")
	style := failureStyle
	if m.width == 0 {
		return []string{style.Render(text)}
	}
	wrapped := strings.Split(lipgloss.NewStyle().Width(m.width).Render(text), "\n")
	for i := range wrapped {
		wrapped[i] = strings.TrimRight(wrapped[i], " ")
	}
	if len(wrapped) > jobDetailStatusLines {
		wrapped = wrapped[:jobDetailStatusLines]
		last := wrapped[jobDetailStatusLines-1]
		wrapped[jobDetailStatusLines-1] = runewidth.Truncate(last, max(m.width-1, 0), "") + "…"
	}
	for i := range wrapped {
		wrapped[i] = style.Render(wrapped[i])
	}
	return wrapped
}

func (m ApexJobsModel) footerView() string {
	hints := []string{"↑/↓ PgUp/PgDn: select", "r: refresh", "q: quit"}
	if len(m.jobs) > 0 {
		hints = append([]string{fmt.Sprintf("%d/%d", m.cursor+1, len(m.jobs))}, hints...)
	}
	return m.clip([]string{infoStyle.Render(strings.Join(hints, " · "))})
}

// clipLines truncates each line to the terminal width.
func (m ApexJobsModel) clipLines(lines []string) []string {
	if m.width == 0 {
		return lines
	}
	clipStyle := lipgloss.NewStyle().MaxWidth(m.width)
	clipped := make([]string, len(lines))
	for i, line := range lines {
		clipped[i] = clipStyle.Render(line)
	}
	return clipped
}

func (m ApexJobsModel) clip(lines []string) string {
	return strings.Join(m.clipLines(lines), "\n")
}

func (m ApexJobsModel) View() string {
	sections := []string{m.headerView(), "", m.tableView(), ""}
	if m.showDetails() {
		sections = append(sections, m.detailView(), "")
	}
	sections = append(sections, m.footerView())
	return strings.Join(sections, "\n")
}
