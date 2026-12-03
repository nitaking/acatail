package azlogtail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type choice struct {
	name, detail, id string
	containers       []string
	info             []string // extra lines for the preview pane, such as an execution's times
}

const appServiceKind = "app-service"

var resourceKinds = []choice{
	{name: "Container Apps", detail: "services", id: "apps"},
	{name: "Container Apps Jobs", detail: "scheduled, event-driven or manual workloads", id: "jobs"},
	{name: "App Service", detail: "web apps", id: appServiceKind},
}

// listReq names one list the picker can show: subscriptions, the apps or
// jobs of a subscription, or the executions of a job.
type listReq struct {
	sub, kind string
	job       choice
}

func (r listReq) key() string {
	switch {
	case r.sub == "":
		return "subscriptions"
	case r.job.name != "":
		return "executions|" + r.sub + "|" + r.job.detail + "|" + r.job.name
	case r.kind != "":
		return r.kind + "|" + r.sub
	}
	return ""
}

type choicesLoaded struct {
	key  string
	rows []choice
	err  error
}

type previewReady uint64

const (
	// listFresh is how long a list fetched in this session is shown without asking Azure again.
	listFresh = time.Minute
	// listStale is how old a list saved by an earlier run may be and still be shown while it refreshes.
	listStale = 30 * 24 * time.Hour
)

type picker struct {
	ctx             context.Context
	az              string
	options         options
	subscription    choice
	kind            string
	job             choice // job whose execution history is listed
	historyFromLive bool   // live logs had no execution or replica
	lists           map[string][]choice
	fetchedAt       map[string]time.Time // lists fetched from Azure in this session
	inflight        map[string]bool
	input           textinput.Model
	selected        int
	width, height   int
	loading         bool // the current list has no rows yet
	refreshing      bool // the current list shows saved rows while Azure is asked again
	listErr         error
	logView         *viewer
	help            *helpView
	stopLogs        func()
	streaming       choice // row whose logs are shown in the right pane
	logFocus        bool   // the right pane has keyboard focus
	zoomed          bool   // logs fill the screen
	container       int    // index into streaming.containers for a job
	previewVersion  previewReady
	previews        map[string]history // completed previews for the current job
}

func newPicker(ctx context.Context, az string, o options) *picker {
	input := textinput.New()
	input.Prompt = "Filter: "
	input.Placeholder = "Type to narrow the list"
	return &picker{
		ctx: ctx, az: az, options: o, input: input, width: 80, height: 24, loading: true,
		lists: map[string][]choice{}, fetchedAt: map[string]time.Time{}, inflight: map[string]bool{},
	}
}

func (p *picker) Init() tea.Cmd { return tea.Batch(p.input.Focus(), p.loadChoices()) }

func (p *picker) currentReq() listReq {
	return listReq{sub: p.subscription.id, kind: p.kind, job: p.job}
}

// cached returns the rows of a list from this session or from the disk cache.
func (p *picker) cached(key string) ([]choice, bool) {
	if rows, ok := p.lists[key]; ok {
		return rows, true
	}
	saved, ok := cacheGet[[]cachedChoice](p.options.cache, key, listStale)
	if !ok {
		return nil, false
	}
	rows := choicesFromCache(saved)
	p.lists[key] = rows
	return rows, true
}

// loadChoices shows the current list at once from the cache, if any, and asks
// Azure for a fresh copy in the background unless one arrived a moment ago.
func (p *picker) loadChoices() tea.Cmd {
	p.resizePickerInput()
	key := p.currentReq().key()
	p.listErr = nil
	if key == "" {
		p.loading, p.refreshing = false, false
		return nil
	}
	_, hit := p.cached(key)
	p.loading = !hit
	if time.Since(p.fetchedAt[key]) < listFresh {
		p.refreshing = false
		return nil
	}
	p.refreshing = hit
	return p.fetch(p.currentReq())
}

func (p *picker) refreshChoices() tea.Cmd {
	req := p.currentReq()
	cmd := p.fetch(req)
	if cmd != nil {
		p.listErr = nil
		p.loading = len(p.lists[req.key()]) == 0
		p.refreshing = !p.loading
	}
	return cmd
}

// prefetch fetches a list the user is likely to open next.
func (p *picker) prefetch(req listReq) tea.Cmd {
	if time.Since(p.fetchedAt[req.key()]) < listFresh {
		return nil
	}
	return p.fetch(req)
}

func (p *picker) fetch(req listReq) tea.Cmd {
	key := req.key()
	if p.inflight[key] {
		return nil
	}
	p.inflight[key] = true
	ctx, az, o := p.ctx, p.az, p.options
	return func() tea.Msg {
		result := choicesLoaded{key: key}
		switch {
		case req.sub == "":
			result.rows, result.err = listSubscriptions(ctx, az)
		case req.job.name != "":
			o.subscription, o.app, o.group = req.sub, req.job.name, req.job.detail
			result.rows, result.err = listExecutions(ctx, az, o)
		default:
			result.rows, result.err = listResources(ctx, az, req.sub, req.kind)
		}
		return result
	}
}

// prefetchResources loads the lists of a subscription concurrently, so the
// next list opens without waiting whichever resource type is picked.
func (p *picker) prefetchResources(sub string) tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(resourceKinds))
	for _, kind := range resourceKinds {
		cmds = append(cmds, p.prefetch(listReq{sub: sub, kind: kind.id}))
	}
	return tea.Batch(cmds...)
}

func (p *picker) applyLoaded(msg choicesLoaded) tea.Cmd {
	delete(p.inflight, msg.key)
	current := msg.key == p.currentReq().key()
	var selectedID string
	if rows := p.matches(); current && p.selected < len(rows) {
		selectedID = rowID(rows[p.selected])
	}
	if msg.err == nil || len(msg.rows) > 0 {
		p.lists[msg.key] = msg.rows
	}
	if msg.err == nil {
		p.fetchedAt[msg.key] = time.Now()
		cachePut(p.options.cache, msg.key, choicesToCache(msg.rows))
	}
	var cmd tea.Cmd
	if msg.key == "subscriptions" && msg.err == nil && len(msg.rows) > 0 && p.subscription.id == "" {
		cmd = p.prefetchResources(msg.rows[0].id) // the default subscription sorts first
	}
	if !current {
		return cmd
	}
	p.loading, p.refreshing, p.listErr = false, false, msg.err
	// Keep the cursor on the same row when a refresh reorders or adds rows.
	rows := p.matches()
	p.selected = max(0, min(p.selected, len(rows)-1))
	for i, row := range rows {
		if rowID(row) == selectedID {
			p.selected = i
			break
		}
	}
	return cmd
}

func rowID(c choice) string {
	if c.id != "" {
		return c.id
	}
	return c.name + "|" + c.detail
}

func (p *picker) closeLogs() {
	if p.stopLogs != nil {
		p.stopLogs()
	}
	p.logView, p.stopLogs = nil, nil
	p.streaming, p.logFocus, p.zoomed, p.container = choice{}, false, false, 0
}

func (p *picker) splitView() bool { return p.kind != "" && !p.zoomed }

func (p *picker) paneWidths() (left, right int) {
	left = min(max(p.width/3, 20), 48)
	if p.job.name != "" {
		left = min(max(p.width*2/5, 34), max(1, p.width/2), 52)
	}
	return left, max(1, p.width-left-1)
}

func (p *picker) resizePickerInput() {
	width := p.width
	if p.splitView() {
		width, _ = p.paneWidths()
	}
	p.input.Width = max(1, width-len(p.input.Prompt)-1)
}

func (p *picker) resizeLogs() {
	if p.logView == nil {
		return
	}
	width := p.width
	if p.splitView() {
		_, width = p.paneWidths()
	}
	p.logView.Update(tea.WindowSizeMsg{Width: width, Height: p.height})
}

func (p *picker) openLogs(o options, row choice) tea.Cmd {
	p.closeLogs()
	p.logView, p.stopLogs = startLogs(p.ctx, p.az, o)
	p.streaming = row
	p.logView.embedded, p.logView.inactive = true, true
	p.resizeLogs()
	return p.logView.Init()
}

// openJobLive streams the latest execution of a job into the right pane.
func (p *picker) openJobLive(job choice, container int) tea.Cmd {
	o := p.options
	o.subscription, o.app, o.group, o.job = p.subscription.id, job.name, job.detail, true
	if container < len(job.containers) {
		o.container = job.containers[container]
	}
	cmd := tea.Batch(p.openLogs(o, job), p.prefetch(listReq{sub: p.subscription.id, kind: p.kind, job: job}))
	p.container = container
	p.logView.paneKeys = "h History  "
	if len(job.containers) > 1 {
		p.logView.paneKeys += "c Container  "
	}
	return cmd
}

func (p *picker) openHistory(job choice, fromLive bool) tea.Cmd {
	p.closeLogs()
	p.job, p.historyFromLive = job, fromLive
	p.previews = make(map[string]history)
	p.resetFilter()
	load := p.loadChoices()
	return tea.Batch(p.input.Focus(), load, p.schedulePreview())
}

func (p *picker) schedulePreview() tea.Cmd {
	p.previewVersion++
	rows := p.matches()
	if p.job.name == "" || p.logFocus || p.selected >= len(rows) || rowID(rows[p.selected]) == rowID(p.streaming) {
		return nil
	}
	if _, cached := p.previews[rows[p.selected].name]; cached {
		return p.openSavedLogs(rows[p.selected])
	}
	version := p.previewVersion
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg { return version })
}

func (p *picker) openSavedLogs(run choice) tea.Cmd {
	o := p.options
	o.subscription, o.app, o.group, o.job, o.historyExecution = p.subscription.id, p.job.name, p.job.detail, true, run.name
	if saved, ok := p.previews[run.name]; ok {
		p.closeLogs()
		p.logView = newViewer(o, nil)
		p.logView.az = p.az
		p.logView.history, p.logView.ended, p.logView.received = saved, true, len(saved.entries) != 0
		p.logView.embedded, p.logView.inactive = true, true
		p.streaming = run
		p.resizeLogs()
		return nil
	}
	return p.openLogs(o, run)
}

func (p *picker) zoomLogs(zoom bool) {
	p.zoomed = zoom
	p.logView.embedded = !zoom
	p.logView.backToList = zoom
	p.resizeLogs()
}

func (p *picker) setLogFocus(focus bool) tea.Cmd {
	p.logFocus = focus
	p.logView.inactive = !focus
	if focus {
		p.input.Blur()
		return nil
	}
	return p.input.Focus()
}

func (p *picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
		if p.help != nil {
			p.help.resize(p.width, p.height)
		}
		p.resizePickerInput()
		p.resizeLogs()
		return p, nil
	case choicesLoaded:
		cmd := p.applyLoaded(msg)
		if p.job.name != "" && msg.key == p.currentReq().key() && !p.logFocus {
			cmd = tea.Batch(cmd, p.schedulePreview())
		}
		return p, cmd
	case previewReady:
		if msg == p.previewVersion && p.job.name != "" && !p.logFocus {
			if rows := p.matches(); p.selected < len(rows) {
				return p, p.openSavedLogs(rows[p.selected])
			}
		}
		return p, nil
	}
	if key, ok := msg.(tea.KeyMsg); ok {
		if p.help != nil {
			switch key.String() {
			case "ctrl+c":
				return p, tea.Quit
			case "esc", "?":
				p.help = nil
				return p, nil
			default:
				var cmd tea.Cmd
				p.help.body, cmd = p.help.body.Update(key)
				return p, cmd
			}
		}
		if key.String() == "?" && !(p.logFocus && p.logView != nil && p.logView.searching) {
			p.help = newHelp(p.width, p.height, pickerHelp+logHelp)
			return p, nil
		}
	}
	var logCmd tea.Cmd
	if p.logView != nil {
		key, isKey := msg.(tea.KeyMsg)
		switch {
		case !isKey:
			// Stream batches reach the right pane whichever side has focus.
			_, logCmd = p.logView.Update(msg)
			if batch, ok := msg.(streamBatch); ok && batch.source == p.logView.events && batch.ended &&
				p.job.name != "" && p.logView.streamErr == nil {
				if len(p.previews) >= 4 {
					clear(p.previews)
				}
				saved := p.logView.history
				saved.entries = append([]logEntry(nil), saved.entries...)
				p.previews[p.streaming.name] = saved
			}
			if batch, ok := msg.(streamBatch); ok && batch.source == p.logView.events &&
				p.kind == "jobs" && p.job.name == "" && !p.logView.received && !p.logView.searching &&
				errors.Is(p.logView.streamErr, errNoLiveExecution) {
				rows := p.matches()
				if p.logFocus || (p.selected < len(rows) && rowID(rows[p.selected]) == rowID(p.streaming)) {
					return p, p.openHistory(p.streaming, true)
				}
			}
		case p.logFocus:
			if !p.logView.searching {
				job := p.streaming
				switch key.String() {
				case "tab":
					if p.zoomed {
						p.zoomLogs(false)
					}
					return p, p.setLogFocus(false)
				case "z":
					p.zoomLogs(!p.zoomed)
					return p, nil
				case "b":
					if p.job.name != "" {
						p.zoomLogs(false)
						return p, p.setLogFocus(false)
					}
				case "esc":
					if p.zoomed && p.logView.inspector != nil {
						p.zoomLogs(false)
					}
				case "h":
					if p.kind == "jobs" && p.job.name == "" {
						return p, p.openHistory(job, false)
					}
				case "c":
					if p.kind == "jobs" && p.job.name == "" && len(job.containers) > 1 {
						zoomed := p.zoomed
						cmd := p.openJobLive(job, (p.container+1)%len(job.containers))
						p.zoomLogs(zoomed)
						return p, tea.Batch(cmd, p.setLogFocus(true))
					}
				}
			}
			_, cmd := p.logView.Update(msg)
			return p, cmd
		}
	}
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "f2":
			if rows := p.matches(); p.kind == "jobs" && p.job.name == "" && p.selected < len(rows) {
				return p, p.openHistory(rows[p.selected], false)
			}
		case "f5":
			if p.job.name != "" {
				return p, p.refreshChoices()
			}
		case "ctrl+o":
			if target, ok := p.portalTarget(); ok {
				return p, openPortal(p.ctx, p.az, target)
			}
		case "tab":
			if p.logView != nil && p.splitView() {
				if p.job.name != "" {
					rows := p.matches()
					if p.selected >= len(rows) || rowID(rows[p.selected]) != rowID(p.streaming) {
						return p, nil
					}
				}
				return p, p.setLogFocus(true)
			}
		case "ctrl+c":
			return p, tea.Quit
		case "esc":
			if p.input.Value() != "" {
				p.resetFilter()
				return p, p.schedulePreview()
			}
			if p.subscription.id == "" {
				return p, tea.Quit
			}
			job := p.job
			switch {
			case p.job.name != "":
				p.job = choice{}
			case p.kind != "":
				p.kind = ""
			default:
				p.subscription = choice{}
			}
			p.closeLogs()
			p.resetFilter()
			if job.name != "" {
				for i, row := range p.matches() {
					if rowID(row) == rowID(job) {
						p.selected = i
						break
					}
				}
			}
			return p, p.loadChoices()
		case "r":
			if p.listErr != nil && p.input.Value() == "" {
				return p, p.refreshChoices()
			}
		case "up", "down", "pgup", "pgdown":
			step := 1
			if key.String() == "pgup" || key.String() == "pgdown" {
				step = p.pageSize()
			}
			if key.String() == "up" || key.String() == "pgup" {
				step = -step
			}
			p.selected = max(0, min(p.selected+step, len(p.matches())-1))
			return p, p.schedulePreview()
		case "enter":
			rows := p.matches()
			if p.selected >= len(rows) {
				return p, nil
			}
			picked := rows[p.selected]
			if p.subscription.id == "" {
				p.subscription = picked
				p.resetFilter()
				return p, tea.Batch(p.loadChoices(), p.prefetchResources(picked.id))
			}
			if p.kind == "" {
				p.kind = picked.id
				p.resetFilter()
				return p, p.loadChoices()
			}
			o := p.options
			o.subscription, o.app, o.group = p.subscription.id, picked.name, picked.detail
			switch {
			case p.job.name != "":
				p.previewVersion++
				var cmd tea.Cmd
				if p.logView == nil || rowID(p.streaming) != rowID(picked) {
					cmd = p.openSavedLogs(picked)
				}
				return p, tea.Batch(cmd, p.setLogFocus(true))
			case p.kind == "jobs":
				return p, p.openJobLive(picked, 0)
			}
			o.appService = p.kind == appServiceKind
			return p, p.openLogs(o, picked)
		}
	}
	before := p.input.Value()
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	if p.input.Value() != before {
		p.selected = 0
		cmd = tea.Batch(cmd, p.schedulePreview())
	}
	return p, tea.Batch(cmd, logCmd)
}

func (p *picker) pageSize() int {
	if p.job.name != "" {
		return max(1, (p.height-3)/2)
	}
	return max(1, p.height-3)
}

func (p *picker) resetFilter() {
	p.input.Reset()
	p.selected = 0
}

func (p *picker) matches() []choice {
	rows := resourceKinds
	if key := p.currentReq().key(); key != "" {
		rows = p.lists[key]
	}
	query := strings.ToLower(strings.TrimSpace(p.input.Value()))
	if query == "" {
		return rows
	}
	var matched []choice
	for _, row := range rows {
		if strings.Contains(strings.ToLower(row.name+" "+row.detail), query) {
			matched = append(matched, row)
		}
	}
	return matched
}

func (p *picker) View() string {
	if p.help != nil {
		return p.help.view()
	}
	if !p.splitView() {
		if p.logView != nil {
			return p.logView.View()
		}
		return strings.Join(p.listLines(max(1, p.width)), "\n")
	}
	leftWidth, rightWidth := p.paneWidths()
	left := p.listLines(leftWidth)
	right := []string{"Press Enter to show the selected app's live logs here."}
	switch {
	case p.job.name != "":
		right = []string{titleStyle.Render("Saved console logs")}
		if p.historyFromLive {
			right = append(right, dimStyle.Render("No live execution. Showing execution history."))
		}
		if rows := p.matches(); p.selected < len(rows) {
			selected := rows[p.selected]
			right = append(right, terminalText(selected.name), terminalText(selected.detail))
			for _, line := range selected.info {
				right = append(right, dimStyle.Render(terminalText(line)))
			}
			right = append(right, "", "Loading preview… Enter focuses the logs.")
		} else {
			right = append(right, "", "Select an execution to see its logs.")
		}
	case p.kind == "jobs":
		right = []string{"Enter streams the latest execution. F2 opens its history."}
	}
	if p.logView != nil && (p.job.name == "" || p.logFocus || (p.selected < len(p.matches()) && rowID(p.matches()[p.selected]) == rowID(p.streaming))) {
		right = strings.Split(p.logView.View(), "\n")
	}
	lines := make([]string, len(left))
	for i, line := range left {
		lines[i] = line + strings.Repeat(" ", max(0, leftWidth-ansi.StringWidth(line))) + "│"
		if i < len(right) {
			lines[i] += ansi.Truncate(right[i], rightWidth, "…")
		}
	}
	return strings.Join(lines, "\n")
}

func (p *picker) listLines(width int) []string {
	title, empty := "Select a subscription", "No subscriptions found. Run az login."
	sub := terminalText(p.subscription.name)
	switch {
	case p.job.name != "":
		title = "Executions / " + terminalText(p.job.name)
		empty = "No executions or saved logs found."
	case p.kind == "jobs":
		title, empty = "Select a Container Apps Job / "+sub, "No Container Apps Jobs in this subscription."
	case p.kind == "apps":
		title, empty = "Select a Container App / "+sub, "No Container Apps in this subscription."
	case p.kind == appServiceKind:
		title, empty = "Select an App Service web app / "+sub, "No App Service web apps in this subscription."
	case p.subscription.id != "":
		title = "Select a resource type / " + sub
	}
	if p.height < 4 {
		return []string{ansi.Truncate(title, width, "…")}
	}
	lines := []string{titleStyle.Render(title), p.input.View()}
	help := "↑↓ Move  Enter Select  Esc Back  Ctrl+C Quit"
	if p.input.Value() != "" {
		help = "↑↓ Move  Enter Select  Esc Clear filter  Ctrl+C Quit"
	} else if p.subscription.id == "" {
		help = "↑↓ Move  Enter Select  Esc Quit"
	}
	if p.splitView() {
		switch {
		case p.logFocus:
			help = "Tab List  Ctrl+C Quit"
		case p.logView != nil:
			help = "Enter Show  Tab Logs  Esc Back"
		default:
			help = "Enter Show  Esc Back"
		}
		if p.job.name != "" {
			switch {
			case p.logFocus:
				help = "Tab Runs  z Expand"
			case p.input.Value() != "":
				help = "Enter Logs  Esc Clear filter"
			case p.logView != nil:
				help = "Enter Logs  Esc Back"
			default:
				help = "Enter Logs  Esc Back"
			}
		} else if p.kind == "jobs" && !p.logFocus {
			help = "F2 History  " + help
		}
	}
	rows := p.matches()
	var notice string
	switch {
	case p.refreshing:
		notice = activeStyle.Render("⟳ Refreshing") + "  "
	case p.listErr != nil && len(rows) > 0:
		if p.job.name != "" {
			notice = errorText.Render("History incomplete") + "  "
		} else {
			notice = errorText.Render("Refresh failed") + "  " + helpLine("r Retry") + "  "
		}
	}
	switch {
	case p.loading:
		lines = append(lines, dimStyle.Render("Loading from Azure CLI…"))
	case p.listErr != nil && len(rows) == 0:
		lines = append(lines, errorText.Render(terminalText(p.listErr.Error())))
		help = "r Retry  Esc Back  Ctrl+C Quit"
		if p.job.name != "" && p.input.Value() != "" {
			help = "Esc Clear filter"
		}
	case len(rows) == 0:
		if strings.TrimSpace(p.input.Value()) != "" {
			empty = "No matches. Press Esc to clear the filter."
		}
		lines = append(lines, dimStyle.Render(empty))
	default:
		start := (p.selected / p.pageSize()) * p.pageSize()
		for i := start; i < min(start+p.pageSize(), len(rows)); i++ {
			marker := []byte("  ")
			if i == p.selected {
				marker[0] = '>'
			}
			if p.logView != nil && rowID(rows[i]) == rowID(p.streaming) {
				marker[1] = '*'
			}
			name := terminalText(rows[i].name)
			switch {
			case i == p.selected:
				name = selectedStyle.Render(name)
			case marker[1] == '*':
				name = activeStyle.Render(name)
			}
			line := string(marker) + name
			if p.job.name != "" {
				lines = append(lines, line)
				if len(lines) < p.height-1 {
					detail := terminalText(rows[i].detail)
					lines = append(lines, "  "+statusStyle(detail).Render(detail))
				}
				continue
			}
			if rows[i].detail != "" {
				line += dimStyle.Render("  (" + terminalText(rows[i].detail) + ")")
			}
			lines = append(lines, line)
		}
		help = fmt.Sprintf("%d/%d  %s", p.selected+1, len(rows), help)
	}
	if p.job.name != "" && !p.logFocus && !p.loading && !p.refreshing {
		help = "F5 Refresh  " + help
	}
	help = "? Help  " + help
	for len(lines) < p.height-1 {
		lines = append(lines, "")
	}
	lines = append(lines, notice+helpLine(help))
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "…")
	}
	return lines
}

func listSubscriptions(ctx context.Context, az string) ([]choice, error) {
	accounts, err := azureList[struct {
		Name, ID  string
		IsDefault bool
	}](ctx, az, "account", "list")
	if err != nil {
		return nil, fmt.Errorf("list subscriptions: %w", err)
	}
	sort.SliceStable(accounts, func(i, j int) bool {
		if accounts[i].IsDefault != accounts[j].IsDefault {
			return accounts[i].IsDefault
		}
		return accounts[i].Name < accounts[j].Name
	})
	var rows []choice
	for _, a := range accounts {
		if a.ID == "" || a.Name == "" {
			continue
		}
		detail := a.ID
		if a.IsDefault {
			detail = "default, " + detail
		}
		rows = append(rows, choice{name: a.Name, detail: detail, id: a.ID})
	}
	return rows, nil
}

func listResources(ctx context.Context, az, sub, kind string) ([]choice, error) {
	args := []string{"containerapp"}
	switch kind {
	case "jobs":
		args = append(args, "job")
	case appServiceKind:
		args = []string{"webapp"}
	}
	apps, err := azureList[struct {
		Name, ResourceGroup, ID string
		Properties              struct {
			Template struct{ Containers []struct{ Name string } }
		}
	}](ctx, az, append(args, "list", "--subscription="+sub)...)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", kind, err)
	}
	var rows []choice
	for _, a := range apps {
		if a.ResourceGroup == "" {
			parts := strings.Split(a.ID, "/")
			for i := 0; i+1 < len(parts); i++ {
				if strings.EqualFold(parts[i], "resourceGroups") {
					a.ResourceGroup = parts[i+1]
					break
				}
			}
		}
		if a.Name != "" && a.ResourceGroup != "" {
			row := choice{name: a.Name, detail: a.ResourceGroup}
			for _, c := range a.Properties.Template.Containers {
				if c.Name != "" {
					row.containers = append(row.containers, c.Name)
				}
			}
			rows = append(rows, row)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].name == rows[j].name {
			return rows[i].detail < rows[j].detail
		}
		return rows[i].name < rows[j].name
	})
	return rows, nil
}

func azureList[T any](ctx context.Context, az string, args ...string) ([]T, error) {
	return azureJSON[[]T](ctx, az, args...)
}

// azureRetries is how many times a read-only Azure CLI call is retried after
// a transient network failure such as "Connection reset by peer".
const azureRetries = 2

func azureJSON[T any](ctx context.Context, az string, args ...string) (T, error) {
	var result T
	var err error
	for attempt := 0; ; attempt++ {
		var data []byte
		var transient bool
		data, transient, err = azureOutput(ctx, az, args...)
		if err == nil {
			if err := json.Unmarshal(data, &result); err != nil {
				return result, fmt.Errorf("decode Azure CLI output: %w", err)
			}
			return result, nil
		}
		if !transient || attempt >= azureRetries {
			return result, err
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
}

// azureOutput runs one Azure CLI call and reports whether a failure looks
// like a transient network problem worth retrying.
func azureOutput(ctx context.Context, az string, args ...string) ([]byte, bool, error) {
	if az == demoAzure {
		return demoAzureOutput(ctx, args)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, az, append(args, "--output", "json", "--only-show-errors")...)
	cmd.WaitDelay = 2 * time.Second
	data, err := cmd.Output()
	if err == nil {
		return data, false, nil
	}
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) != 0 {
		stderr := string(exit.Stderr)
		return nil, isTransientAzureError(stderr), errors.New(azureDiagnostic(stderr))
	}
	return nil, false, err
}

func isTransientAzureError(stderr string) bool {
	for _, s := range []string{"Connection reset by peer", "Connection aborted", "RemoteDisconnected",
		"Read timed out", "Max retries exceeded", "Temporary failure in name resolution"} {
		if strings.Contains(stderr, s) {
			return true
		}
	}
	return false
}

// portalTarget is the Azure resource for the selected row: a subscription, an
// app or job, or the job of a selected execution.
func (p *picker) portalTarget() (portalTarget, bool) {
	rows := p.matches()
	switch {
	case p.subscription.id == "":
		if p.selected < len(rows) {
			return portalTarget{subscription: rows[p.selected].id}, true
		}
	case p.job.name != "":
		return portalTarget{subscription: p.subscription.id, group: p.job.detail, name: p.job.name, job: true}, true
	case p.kind == "":
		return portalTarget{subscription: p.subscription.id}, true
	case p.kind != "" && p.selected < len(rows):
		row := rows[p.selected]
		return portalTarget{
			subscription: p.subscription.id, group: row.detail, name: row.name,
			job: p.kind == "jobs", appService: p.kind == appServiceKind,
		}, true
	}
	return portalTarget{}, false
}
