package azlogtail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

var filters = []level{unknown, info, warn, failure}

type viewer struct {
	target        string
	events        <-chan streamEvent
	history       history
	snapshot      []logEntry
	paused        bool
	pauseReceived int
	offset        int
	filter        int
	query         string
	input         textinput.Model
	searching     bool
	inspector     *logInspector
	help          *helpView
	raw           bool
	width, height int
	received      bool
	ended         bool
	streamErr     error
	backToList    bool
	archived      bool
	embedded      bool   // shown in the right pane next to the picker list
	paneKeys      string // extra keys the picker handles for this pane
	inactive      bool   // the picker list has keyboard focus
	az            string
	portal        portalTarget
	name          string // used in the names of saved log files
}

func newViewer(o options, events <-chan streamEvent) *viewer {
	input := textinput.New()
	input.Prompt = "Search: "
	input.CharLimit = 256
	target := o.app + " / " + o.group
	if o.container != "" {
		target += " / " + o.container
	}
	if o.historyExecution != "" {
		target = o.historyExecution
	}
	name := o.app
	if o.historyExecution != "" {
		name = o.historyExecution
	}
	return &viewer{
		portal: portalTarget{subscription: o.subscription, group: o.group, name: o.app, job: o.job, appService: o.appService},
		name:   name,
		target: terminalText(target), events: events,
		query: strings.TrimSpace(terminalText(o.initialQuery)), input: input, width: 80, height: 24, archived: o.historyExecution != "",
	}
}

type streamBatch struct {
	source <-chan streamEvent
	events []streamEvent
	ended  bool
}

func (v *viewer) readStream() tea.Msg {
	e, ok := <-v.events
	if !ok {
		return streamBatch{source: v.events, ended: true}
	}
	batch := streamBatch{source: v.events, events: []streamEvent{e}}
	for len(batch.events) < 32 {
		select {
		case e, ok := <-v.events:
			if !ok {
				batch.ended = true
				return batch
			}
			batch.events = append(batch.events, e)
		default:
			return batch
		}
	}
	return batch
}

func (v *viewer) Init() tea.Cmd { return v.readStream }

func (v *viewer) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case streamBatch:
		if msg.source != v.events {
			return v, nil
		}
		for _, e := range msg.events {
			if e.err != nil {
				v.streamErr = e.err
			} else {
				v.history.add(e.entry)
				v.received = true
				if v.paused {
					v.pauseReceived++
				}
			}
		}
		v.ended = msg.ended
		if !v.ended {
			return v, v.readStream
		}
	case tea.WindowSizeMsg:
		v.width, v.height = msg.Width, msg.Height
		if v.help != nil {
			v.help.resize(v.width, v.height)
		}
		v.input.Width = max(1, msg.Width-len(v.input.Prompt)-1)
		if v.inspector != nil {
			v.inspector.resize(v.width, v.height)
		}
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return v, tea.Quit
		}
		if v.help != nil {
			switch msg.String() {
			case "esc", "?":
				v.help = nil
			default:
				var cmd tea.Cmd
				v.help.body, cmd = v.help.body.Update(msg)
				return v, cmd
			}
			return v, nil
		}
		if msg.String() == "?" && !v.searching {
			v.help = newHelp(v.width, v.height, logHelp)
			return v, nil
		}
		if v.inspector != nil {
			switch msg.String() {
			case "q":
				return v, tea.Quit
			case "esc":
				v.inspector = nil
			case "s":
				if v.inspector.pinned {
					v.inspector.setFormat(inspectSQL)
				} else if v.inspector.format == inspectJSON && len(v.inspector.entries) > 0 {
					v.inspector.inspectCurrentAs(inspectSQL)
				} else if v.inspector.format == inspectSQL {
					v.inspector = nil
				} else {
					v.openInspector(inspectSQL)
				}
			case "j":
				if v.inspector.pinned {
					v.inspector.setFormat(inspectJSON)
				} else if v.inspector.format == inspectJSON {
					return v, v.inspector.update(msg)
				} else {
					v.openInspector(inspectJSON)
				}
			case "v":
				v.inspector.inspectCurrentAs(inspectRaw)
			case "y":
				if len(v.inspector.entries) > 0 {
					return v, copyCmd(v.inspector.text, "the "+string(v.inspector.format)+" text")
				}
			default:
				return v, v.inspector.update(msg)
			}
			return v, nil
		}
		if v.searching {
			switch msg.String() {
			case "enter":
				v.query = strings.TrimSpace(terminalText(v.input.Value()))
				v.offset = 0
				fallthrough
			case "esc":
				v.searching = false
				v.input.Blur()
				return v, nil
			}
			break
		}
		switch msg.String() {
		case "q":
			return v, tea.Quit
		case "f":
			v.filter = (v.filter + 1) % len(filters)
			v.offset = 0
		case "/":
			v.searching = true
			v.input.SetValue(v.query)
			v.input.CursorEnd()
			return v, v.input.Focus()
		case "esc":
			v.query = ""
			v.offset = 0
		case " ", "end":
			if v.paused {
				v.paused, v.snapshot, v.offset = false, nil, 0
				v.pauseReceived = 0
			} else if msg.String() == " " {
				v.pause()
			}
		case "up", "pgup":
			v.pause()
			step := 1
			if msg.String() == "pgup" {
				step = max(1, v.height-3)
			}
			count := 0
			query := strings.ToLower(v.query)
			for _, e := range v.snapshot {
				if v.matches(e, query) {
					count++
				}
			}
			v.offset = min(v.offset+step, max(0, count-1))
		case "down", "pgdown":
			step := 1
			if msg.String() == "pgdown" {
				step = max(1, v.height-3)
			}
			v.offset = max(0, v.offset-step)
		case "v":
			v.raw = !v.raw
		case "enter":
			v.inspectSelected()
		case "s":
			v.openInspector(inspectSQL)
		case "j":
			v.openInspector(inspectJSON)
		case "y":
			if e, ok := v.selectedEntry(); ok {
				return v, copyCmd(e.raw, "the selected log")
			}
		case "w":
			return v, v.saveLogs()
		case "p":
			if prompt, ok := v.agentPrompt(); ok {
				return v, copyCmd(prompt, "a prompt for an AI agent")
			}
		case "o":
			if v.portal.name != "" {
				return v, openPortal(context.Background(), v.az, v.portal)
			}
		case "m":
			// A separator, like k9s, to tell what came after a deploy or a retry.
			v.history.add(logEntry{mark: true, timestamp: time.Now().UTC().Format("15:04:05")})
		}
	}
	if v.searching {
		var cmd tea.Cmd
		v.input, cmd = v.input.Update(msg)
		return v, cmd
	}
	return v, nil
}

func (v *viewer) pause() {
	if !v.paused {
		v.paused = true
		v.snapshot = append([]logEntry(nil), v.history.entries...)
	}
}

func (v *viewer) matches(e logEntry, query string) bool {
	return e.mark || e.level >= filters[v.filter] && (query == "" || strings.Contains(strings.ToLower(e.source+e.raw), query) ||
		strings.Contains(strings.ToLower(e.source+e.message), query) || strings.Contains(strings.ToLower(e.fields), query) ||
		strings.Contains(strings.ToLower(e.sql), query))
}

func (v *viewer) View() string {
	if v.help != nil {
		return v.help.view()
	}
	if v.inspector != nil {
		return v.inspector.view(v.inactive, v.embedded || v.backToList)
	}
	status := "LIVE"
	switch {
	case v.streamErr != nil:
		status = "ERROR"
	case v.archived && v.ended:
		status = "HISTORY"
	case v.archived:
		status = "LOADING"
	case v.ended:
		status = "ENDED"
	case !v.received:
		status = "WAITING"
	}
	filter := "ALL"
	if v.filter > 0 {
		filter = filters[v.filter].String() + "+"
	}
	header := badge(status)
	if v.paused {
		header = badge("PAUSED") + dimStyle.Render(fmt.Sprintf(" +%d received", v.pauseReceived)) + "  " + header
	}
	header += "  " + levelStyles[filters[v.filter]].Render(filter) + dimStyle.Render("  UTC")
	if v.raw {
		header += "  " + dimStyle.Render("[RAW]")
	}
	header += "  " + titleStyle.Render(v.target)
	if v.query != "" {
		header += "  Search: " + matchStyle.Render(v.query)
	}
	pauseAction := "Pause"
	if v.paused {
		pauseAction = "Resume"
	}
	help := "Enter Detail  ↑↓ Select  s SQL  j JSON  f Level  / Search  Space " + pauseAction + "  v Raw  y Copy  p Prompt  w Save  o Portal  m Mark  q Quit"
	if v.backToList {
		back := "Tab List  "
		if v.archived {
			back = "b Runs  "
		}
		help = "z Split  " + back + v.paneKeys + help
	}
	if v.embedded {
		tab := "Tab List  "
		if v.archived {
			tab = "Tab Runs  "
		}
		help = tab + "z Expand  " + v.paneKeys + help
	}
	if v.inactive {
		help = "Tab Focus logs, then z Expand"
		if v.archived {
			help = "Tab Logs  s SQL  j JSON"
		} else if v.paneKeys != "" {
			help += "  " + strings.TrimSpace(v.paneKeys)
		}
	} else if v.searching {
		help = "Enter Apply search  Esc Cancel"
	} else if v.query != "" {
		help = "Esc Clear  " + help
	}
	if v.paused && !v.inactive && !v.searching {
		help = "End Latest  " + help
	}
	if !v.searching {
		help = "? Help  " + help
	}
	width := max(1, v.width)
	if v.height < 4 {
		return ansi.Truncate(header, width, "")
	}
	lines := []string{header}
	limit := v.height - 2
	if v.searching {
		limit--
	}
	if v.archived && v.ended && v.streamErr == nil && v.history.received > 0 && limit > 1 {
		summary := fmt.Sprintf("Last %d days · %d console logs", savedLogDays, v.history.received)
		if v.history.received >= historyLines {
			summary = fmt.Sprintf("Query limit reached: %d logs · last %d days", historyLines, savedLogDays)
		}
		lines = append(lines, dimStyle.Render(summary))
		limit--
	}
	if v.streamErr != nil && limit > 1 {
		message := v.streamErr.Error()
		if v.embedded && errors.Is(v.streamErr, errNoLiveExecution) {
			message = "No live execution. Press Tab, then h for this job's history."
			if !v.inactive {
				message = "No live execution. Press h for this job's history."
			}
		}
		wrapped := strings.Split(ansi.Wrap(terminalText(message), width, ""), "\n")
		wrapped = wrapped[:min(len(wrapped), 3, limit-1)]
		for _, line := range wrapped {
			lines = append(lines, errorText.Render(line))
		}
		limit -= len(wrapped)
	}
	body := v.visibleLogs(width, limit)
	if len(body) == 0 {
		empty := "No matching logs. Try f or Esc."
		if v.paused && len(v.snapshot) == 0 {
			empty = "No logs in paused view. Press End or Space to resume."
		} else if !v.received {
			switch status {
			case "ERROR":
				empty = "Could not stream logs. Press q to see the full error."
				if v.archived {
					empty = "Could not read saved console logs."
				} else if v.embedded {
					empty = "Could not stream logs."
				}
			case "ENDED":
				empty = "Stream ended without logs."
			case "HISTORY":
				empty = fmt.Sprintf("0 saved console logs in the last %d days for this execution.", savedLogDays)
			case "LOADING":
				empty = "Loading saved console logs…"
			default:
				empty = "Waiting for console logs…"
			}
		}
		body = []string{dimStyle.Render(empty)}
	}
	lines = append(lines, body...)
	foot := v.height - 1
	if v.searching {
		foot--
	}
	for len(lines) < foot {
		lines = append(lines, "")
	}
	if v.searching {
		lines = append(lines, v.input.View())
	}
	lines = append(lines, helpLine(help))
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "…")
	}
	return strings.Join(lines, "\n")
}

func (v *viewer) visibleLogs(width, limit int) []string {
	entries := v.history.entries
	if v.paused {
		entries = v.snapshot
	}
	query, skip := strings.ToLower(v.query), v.offset
	var reversed []string
	for i := len(entries) - 1; i >= 0 && len(reversed) < limit; i-- {
		e := entries[i]
		if !v.matches(e, query) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if e.mark {
			label := " " + e.timestamp + " "
			side := max(0, width-len(label)) / 2
			reversed = append(reversed, selectedStyle.Render(strings.Repeat("─", side)+label+strings.Repeat("─", max(0, width-len(label)-side))))
			continue
		}
		message := e.message
		if v.raw {
			message = e.raw
		} else {
			if e.sql != "" {
				message += "  sql=[s SQL]"
			}
			if e.fields != "" {
				message += "  " + e.fields
			}
		}
		line := fmt.Sprintf("%s  %-7s  %s%s", e.timestamp, e.level, e.source, message)
		if !v.raw {
			display := styleLogLine(ansi.Truncate(line, width, "…"), e.level, query, width >= logPrefix, e.fields != "" || e.sql != "")
			if len(reversed) == 0 && v.paused && !v.inactive {
				display = titleStyle.Render("›") + ansi.Truncate(display, max(0, width-1), "…")
			}
			reversed = append(reversed, display)
			continue
		}
		wrapped := strings.Split(ansi.Hardwrap(line, width, true), "\n")
		for j := range wrapped {
			wrapped[j] = styleLogLine(wrapped[j], e.level, query, j == 0, v.raw || e.fields != "" || e.sql != "")
		}
		room := limit - len(reversed)
		if len(wrapped) > room {
			if len(reversed) == 0 {
				wrapped = wrapped[:room]
				wrapped[room-1] = ansi.Truncate(wrapped[room-1], max(0, width-1), "") + "…"
			} else {
				wrapped = wrapped[len(wrapped)-room:]
			}
		}
		for _, w := range slices.Backward(wrapped) {
			reversed = append(reversed, w)
		}
	}
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	return reversed
}

// logPrefix is the width of "15:04:05  LEVEL    " before each message.
const logPrefix = 8 + 2 + 7 + 2

// styleLogLine colors one wrapped line of plain text: a dim timestamp, the
// level in its color, a colored [container] prefix, and search matches.
func styleLogLine(line string, l level, query string, first, structured bool) string {
	message := levelStyles[unknown].UnsetForeground()
	if l == failure {
		message = errorText
	}
	text := highlight
	if structured {
		text = styleFields
	}
	if !first || len(line) < logPrefix {
		return text(line, query, message)
	}
	out := dimStyle.Render(line[:8]) + "  " + levelStyles[l].Render(line[10:17]) + "  "
	rest := line[logPrefix:]
	if strings.HasPrefix(rest, "[") {
		if end := strings.Index(rest, "] "); end > 0 {
			out += sourceStyle(rest[1:end]).Render(rest[:end+1])
			rest = rest[end+1:]
		}
	}
	return out + text(rest, query, message)
}

// saveLogs writes the logs that match the current level and search to a file,
// oldest first: each original line after its time and container.
func (v *viewer) saveLogs() tea.Cmd {
	query := strings.ToLower(v.query)
	var out strings.Builder
	count := 0
	for _, e := range v.shownEntries() {
		if !v.matches(e, query) {
			continue
		}
		if e.mark {
			fmt.Fprintf(&out, "--- %s ---\n", e.timestamp)
			continue
		}
		out.WriteString(logLine(e) + "\n")
		count++
	}
	if count == 0 {
		return notice("No matching logs to save")
	}
	name := invokedName() + "-" + fileSafe(v.name) + "-" + time.Now().Format("20060102-150405") + ".log"
	path, err := saveFile("", name, []byte(out.String()))
	if err != nil {
		return noticeError(fmt.Errorf("save logs: %w", err))
	}
	return notice("Saved %d logs to %s", count, path)
}

func logLine(e logEntry) string { return e.timestamp + " " + e.source + e.raw }

// promptContext is how many matching logs before the selected one go into an
// agent prompt, and promptLineLimit how long each may be.
const (
	promptContext   = 50
	promptLineLimit = 2000
)

// agentPrompt describes the selected log, the logs before it and where they
// come from, in Markdown for pasting into an AI coding agent.
func (v *viewer) agentPrompt() (string, bool) {
	selected, ok := v.selectedEntry()
	if !ok {
		return "", false
	}
	query := strings.ToLower(v.query)
	var before []string
	found := false
	for _, e := range slices.Backward(v.shownEntries()) {
		if !found {
			found = e == selected
			continue
		}
		if e.mark || !v.matches(e, query) {
			continue
		}
		if len(before) == promptContext {
			break
		}
		before = append(before, clip(logLine(e)))
	}
	slices.Reverse(before)

	var b strings.Builder
	service, kind := "Azure Container Apps", "Container App"
	switch {
	case v.portal.job:
		kind = "Container Apps job"
	case v.portal.appService:
		service, kind = "Azure App Service", "App Service web app"
	}
	fmt.Fprintf(&b, "Help me investigate these logs from %s.\n\n", service)
	fmt.Fprintf(&b, "- %s: `%s`\n", kind, v.portal.name)
	if v.portal.group != "" {
		fmt.Fprintf(&b, "- Resource group: `%s`\n", v.portal.group)
	}
	if v.portal.subscription != "" {
		fmt.Fprintf(&b, "- Subscription: `%s`\n", v.portal.subscription)
	}
	if v.archived {
		fmt.Fprintf(&b, "- Execution: `%s` (saved console logs from Log Analytics)\n", v.name)
	} else if v.portal.appService {
		b.WriteString("- Source: App Service live log stream\n")
	} else {
		b.WriteString("- Source: live console logs\n")
	}
	if v.filter > 0 {
		fmt.Fprintf(&b, "- Shown levels: %s and above\n", filters[v.filter])
	}
	if v.query != "" {
		fmt.Fprintf(&b, "- Search: `%s`\n", v.query)
	}
	b.WriteString("- Times are UTC.\n\nSelected log:\n\n")
	b.WriteString(fence(clip(logLine(selected))))
	if len(before) > 0 {
		fmt.Fprintf(&b, "\nThe %d logs before it, oldest first:\n\n", len(before))
		b.WriteString(fence(strings.Join(before, "\n")))
	}
	return b.String(), true
}

func clip(line string) string {
	if len(line) <= promptLineLimit {
		return line
	}
	return ansi.Truncate(line, promptLineLimit, "…")
}

// fence wraps text in a code block whose fence is longer than any backtick
// run inside it.
func fence(text string) string {
	ticks := "```"
	for strings.Contains(text, ticks) {
		ticks += "`"
	}
	return ticks + "\n" + text + "\n" + ticks + "\n"
}
