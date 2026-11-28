package sf

import (
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/ForceCLI/force/sf/plugins"
)

// pluginTopic is a topic of the installed plugins, as oclif's
// Config.loadTopics collects topics: the topics the manifests declare, then
// each prefix of each command id, including the whole id, described by the
// summary of the first command that has it.
type pluginTopic struct {
	id      string
	summary string
}

func pluginTopics(records []plugins.Record) map[string]*pluginTopic {
	topics := map[string]*pluginTopic{}
	for _, record := range records {
		for _, topic := range record.Manifest.Topics {
			if existing, ok := topics[topic.ID]; ok {
				if topic.Summary != "" {
					existing.summary = topic.Summary
				}
				continue
			}
			topics[topic.ID] = &pluginTopic{id: topic.ID, summary: topic.Summary}
		}
	}
	for _, record := range records {
		for _, command := range record.Manifest.Commands {
			words := command.Words()
			for n := len(words); n > 0; n-- {
				id := strings.Join(words[:n], " ")
				if _, ok := topics[id]; !ok {
					topics[id] = &pluginTopic{id: id, summary: command.Summary}
				}
			}
		}
	}
	return topics
}

// pluginTopicHelp returns the help sf prints for a topic of the installed
// plugins (oclif's Help.showTopicHelp with sf's theme), and whether words
// name such a topic: a topic with subtopics or commands one word deeper.
func pluginTopicHelp(records []plugins.Record, words []string, maxWidth int, color bool) (string, bool) {
	topics := pluginTopics(records)
	name := strings.Join(words, " ")
	topic, ok := topics[name]
	if !ok {
		return "", false
	}
	depth := len(words) + 1
	// oclif lists a subtopic only when it has a deeper topic, that is when
	// a command id continues below it.
	var subtopics [][2]string
	for id, sub := range topics {
		if !strings.HasPrefix(id, name+" ") || len(strings.Fields(id)) != depth {
			continue
		}
		for other := range topics {
			if strings.HasPrefix(other, id+" ") {
				subtopics = append(subtopics, [2]string{id, firstLine(sub.summary)})
				break
			}
		}
	}
	var commands [][2]string
	seen := map[string]bool{}
	for _, record := range records {
		for _, command := range record.Manifest.Commands {
			if strings.HasPrefix(command.ID, name+" ") && len(command.Words()) == depth && !seen[command.ID] {
				seen[command.ID] = true
				commands = append(commands, [2]string{command.ID, firstLine(command.Summary)})
			}
		}
	}
	if len(subtopics) == 0 && len(commands) == 0 {
		return "", false
	}
	sort.Slice(subtopics, func(i, j int) bool { return subtopics[i][0] < subtopics[j][0] })
	sort.Slice(commands, func(i, j int) bool { return commands[i][0] < commands[j][0] })

	h := helpLayout{maxWidth: maxWidth, color: color}
	description := strings.ReplaceAll(topic.summary, "<%= config.bin %>", binName)
	lines := strings.Split(description, "\n")
	parts := []string{lines[0], h.section("USAGE", h.paint(themeDollarSign, "$")+" "+h.paint(themeBin, binName)+" "+name+" COMMAND")}
	if rest := strings.Join(lines[1:], "\n"); rest != "" {
		parts = append(parts, h.section("DESCRIPTION", h.wrap(rest, 0)))
	}
	var b strings.Builder
	b.WriteString(strings.Join(parts, "\n\n") + "\n\n")
	if len(subtopics) > 0 {
		b.WriteString(h.section("TOPICS", h.renderList(subtopics, 2)) + "\n\n")
	}
	if len(commands) > 0 {
		b.WriteString(h.section("COMMANDS", h.renderList(commands, 2)) + "\n\n")
	}
	return b.String(), true
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.ReplaceAll(text, "<%= config.bin %>", binName), "\n")
	return line
}

// The colors of sf's theme.json for help.
var (
	themeSectionHeader = style{"\x1b[34m\x1b[1m", "\x1b[22m\x1b[39m"}
	themeDollarSign    = style{"\x1b[32m", "\x1b[39m"}
	themeBin           = style{"\x1b[94m", "\x1b[39m"}
	themeCommand       = style{"\x1b[94m", "\x1b[39m"}
)

// helpLayout lays out help text as oclif's HelpFormatter does.
type helpLayout struct {
	maxWidth int
	color    bool
}

func (h helpLayout) paint(s style, text string) string {
	if !h.color {
		return text
	}
	return s.open + text + s.close
}

func (h helpLayout) section(header, body string) string {
	return h.paint(themeSectionHeader, header) + "\n" + indentLines(body, 2)
}

func (h helpLayout) wrap(text string, spacing int) string {
	return wrapHard(text, h.maxWidth-spacing)
}

// renderList is HelpFormatter.renderList with a newline spacer: names on
// the left, descriptions wrapped beside them, or each entry on its own
// lines when a description needs more than five lines.
func (h helpLayout) renderList(rows [][2]string, indentation int) string {
	maxLength := 0
	for _, row := range rows {
		maxLength = max(maxLength, utf8.RuneCountInString(row[0]))
	}
	multiline := func() string {
		var b strings.Builder
		for _, row := range rows {
			b.WriteString(h.paint(themeCommand, h.wrap(strings.TrimSpace(row[0]), indentation)))
			if row[1] != "" {
				b.WriteString("\n" + indentLines(h.wrap(strings.TrimSpace(row[1]), indentation+2), 4))
			}
			b.WriteString("\n\n")
		}
		return strings.TrimSpace(b.String())
	}
	var entries []string
	for _, row := range rows {
		entry := h.paint(themeCommand, row[0])
		if row[1] == "" {
			entries = append(entries, strings.TrimSpace(entry))
			continue
		}
		lines := strings.Split(h.wrap(strings.TrimSpace(row[1]), indentation+maxLength+2), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		entry += strings.Repeat(" ", maxLength-utf8.RuneCountInString(row[0])+2) + lines[0]
		if len(lines) > 5 {
			return multiline()
		}
		if len(lines) > 1 {
			entry += "\n" + indentLines(strings.Join(lines[1:], "\n"), maxLength+2)
		}
		entries = append(entries, entry)
	}
	return strings.TrimSpace(strings.Join(entries, "\n"))
}

// indentLines indents each line that is not empty, as indent-string does.
func indentLines(text string, spacing int) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = strings.Repeat(" ", spacing) + line
		}
	}
	return strings.Join(lines, "\n")
}

// wrapHard wraps each line of text at columns as wrap-ansi does with
// {hard: true}: words are separated by single spaces, a word that does not
// fit starts a new line, a word longer than columns is broken, and spaces
// at the start and end of each line are removed.
func wrapHard(text string, columns int) string {
	if columns < 1 {
		return text
	}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		out = append(out, wrapLineHard(line, columns)...)
	}
	return strings.Join(out, "\n")
}

func wrapLineHard(text string, columns int) []string {
	words := strings.Split(text, " ")
	rows := []string{""}
	for i, word := range words {
		last := len(rows) - 1
		rows[last] = strings.TrimLeft(rows[last], " ")
		rowLength := utf8.RuneCountInString(rows[last])
		if i != 0 && rowLength > 0 {
			rows[last] += " "
			rowLength++
		}
		length := utf8.RuneCountInString(word)
		if length > columns {
			remaining := columns - rowLength
			breaksThisLine := 1 + (length-remaining-1)/columns
			breaksNextLine := (length - 1) / columns
			if breaksNextLine < breaksThisLine {
				rows = append(rows, "")
			}
			rows = wrapWordHard(rows, word, columns)
			continue
		}
		if rowLength+length > columns && rowLength > 0 && length > 0 {
			rows = append(rows, "")
		}
		rows[len(rows)-1] += word
	}
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	return rows
}

// wrapWordHard is wrap-ansi's wrapWord for text without escape codes: it
// fills the last row up to columns and continues on new rows.
func wrapWordHard(rows []string, word string, columns int) []string {
	characters := []rune(word)
	visible := utf8.RuneCountInString(rows[len(rows)-1])
	for i, r := range characters {
		if visible+1 <= columns {
			rows[len(rows)-1] += string(r)
		} else {
			rows = append(rows, string(r))
			visible = 0
		}
		visible++
		if visible == columns && i < len(characters)-1 {
			rows = append(rows, "")
			visible = 0
		}
	}
	return rows
}

// helpWidth is oclif's stdtermwidth: OCLIF_COLUMNS, or the width of the
// terminal stdout is (at least 40), or 80 when stdout is not a terminal.
func helpWidth(out io.Writer) int {
	if columns, err := strconv.Atoi(os.Getenv("OCLIF_COLUMNS")); err == nil && columns > 0 {
		return columns
	}
	if file, ok := out.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		width, _, err := term.GetSize(int(file.Fd()))
		switch {
		case err != nil || width < 1:
			return 80
		case width < 40:
			return 40
		}
		return width
	}
	return 80
}

// helpColorEnabled reports whether sf colors help: oclif colors with the
// theme when supports-color finds color support on both stdout and
// stderr, which needs FORCE_COLOR or two terminals, and ansis then applies
// it unless NO_COLOR is set.
func helpColorEnabled(out io.Writer) bool {
	if force, ok := os.LookupEnv("FORCE_COLOR"); ok && force != "" {
		return force != "0" && force != "false"
	}
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	isTerminal := func(w io.Writer) bool {
		file, ok := w.(*os.File)
		return ok && term.IsTerminal(int(file.Fd()))
	}
	return isTerminal(out) && isTerminal(os.Stderr)
}
