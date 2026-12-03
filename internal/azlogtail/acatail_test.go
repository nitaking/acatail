package azlogtail

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestOptions(t *testing.T) {
	o, err := parseArgs([]string{"api", "-g", "prod", "--subscription", "Test Subscription", "--replica", "api-1"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"containerapp", "logs", "show", "--name=api", "--resource-group=prod", "--follow",
		"--type", "console", "--format", "json", "--tail", "50", "--only-show-errors", "--subscription=Test Subscription", "--replica=api-1"}
	if got := o.azureArgs(); !slices.Equal(got, want) {
		t.Fatalf("Azure arguments = %q, want %q", got, want)
	}
	for _, args := range [][]string{{"-g", "prod"}, {"api"}, {"--demo", "api"}, {"--demo", "-g", "prod"}, {"--demo", "--live-demo"}} {
		if _, err := parseArgs(args, io.Discard); err == nil {
			t.Errorf("parseArgs(%q) succeeded unexpectedly", args)
		}
	}
	if demo, err := parseArgs([]string{"--demo"}, io.Discard); err != nil || !demo.demo || demo.app != "" {
		t.Fatalf("demo should open the picker: %+v, %v", demo, err)
	}
	if live, err := parseArgs([]string{"--live-demo", "--filter", "timeout"}, io.Discard); err != nil || live.app == "" || live.initialQuery != "timeout" {
		t.Fatalf("live demo should open one app's logs: %+v, %v", live, err)
	}
	if picker, err := parseArgs(nil, io.Discard); err != nil || picker.app != "" || picker.demo {
		t.Fatalf("interactive options = %+v, %v", picker, err)
	}
}

func TestHelpWithoutAzure(t *testing.T) {
	// Arrange
	var output strings.Builder
	v := newViewer(options{initialQuery: "timeout"}, nil)
	p := newPicker(context.Background(), "", options{})
	helpKey := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}}

	// Act
	_, err := parseArgs([]string{"--help"}, &output)
	v.Update(helpKey)
	logHelp := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyEsc})
	p.Update(helpKey)

	// Assert
	if err == nil || !strings.Contains(output.String(), "azlogtail --demo") || !strings.Contains(output.String(), "press ?") {
		t.Fatalf("unexpected command help: %v\n%s", err, output.String())
	}
	if !strings.Contains(logHelp, "EVENT DETAILS") || v.help != nil || v.query != "timeout" {
		t.Fatal("log help should close without changing the search")
	}
	if !strings.Contains(p.View(), "RESOURCE LISTS") {
		t.Fatal("picker help should explain resource navigation")
	}
}

func TestSavedLogsDistinguishEmptyFailureAndLimit(t *testing.T) {
	// Arrange
	newHistoryView := func() *viewer {
		return newViewer(options{historyExecution: "batch-run"}, nil)
	}
	empty, failed, atLimit := newHistoryView(), newHistoryView(), newHistoryView()
	events := make([]streamEvent, historyLines)
	for i := range events {
		events[i].entry = parseLog("saved console output")
	}

	// Act
	empty.Update(streamBatch{ended: true})
	failed.Update(streamBatch{ended: true, events: []streamEvent{{err: fmt.Errorf("workspace access denied")}}})
	atLimit.Update(streamBatch{ended: true, events: events})

	// Assert
	if !strings.Contains(empty.View(), "0 saved console logs in the last 30 days") {
		t.Fatalf("missing empty-result notice:\n%s", empty.View())
	}
	if screen := failed.View(); !strings.Contains(screen, "workspace access denied") || strings.Contains(screen, "0 saved") {
		t.Fatalf("failed query should show its error, not an empty result:\n%s", screen)
	}
	if screen := atLimit.View(); !strings.Contains(screen, "Query limit reached: 1000 logs") || !strings.Contains(screen, "saved console output") {
		t.Fatalf("limit notice should appear alongside the logs:\n%s", screen)
	}
}

func TestParseLog(t *testing.T) {
	for _, tt := range []struct {
		line, timestamp, message string
		level                    level
	}{
		{`{"TimeStamp":"2026-11-26T23:00:15.1234567+09:00","Log":"{\"level\":\"warning\",\"message\":\"slow query\"}"}`, "14:00:15", "slow query", warn},
		{`{"TimeStamp":"2026-11-26T14:00:16Z","Stream":"stderr","Log":"no severity"}`, "14:00:16", "no severity", unknown},
		{`{"level":42,"severity":"critical","msg":"failed"}`, "--:--:--", "failed", failure},
		{`{"level":"info","message":"line 1\n\u001b[31mline 2\u001b[0m"}`, "--:--:--", "line 1 line 2", info},
		{`ERROR plain text`, "--:--:--", "ERROR plain text", unknown},
	} {
		e := parseLog(tt.line)
		if e.timestamp != tt.timestamp || e.level != tt.level || e.message != tt.message {
			t.Errorf("parseLog(%q) = %+v; want %s %s %q", tt.line, e, tt.timestamp, tt.level, tt.message)
		}
	}
}

func TestViewerFiltersAndPause(t *testing.T) {
	v := newViewer(options{app: "api", group: "prod"}, nil)
	add := func(lines ...string) {
		var batch streamBatch
		for _, line := range lines {
			batch.events = append(batch.events, streamEvent{entry: parseLog(line)})
		}
		v.Update(batch)
	}
	key := func(r rune) { v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}) }
	assertView := func(want, unwanted string) {
		t.Helper()
		s := v.View()
		if !strings.Contains(s, want) || strings.Contains(s, unwanted) {
			t.Fatalf("wanted %q, not %q in:\n%s", want, unwanted, s)
		}
	}
	add(`{"level":"info","msg":"health check"}`, `{"level":"warn","msg":"slow query","table":"orders"}`)
	key('f')
	key('f')
	assertView("slow query", "health check")
	v.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	add(`{"level":"error","msg":"new error"}`)
	assertView(" PAUSED ", "new error")
	assertView("+1 received", "new error")
	key('/')
	v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ORDERS")})
	v.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assertView("slow query", "new error")
	v.Update(tea.KeyMsg{Type: tea.KeyEnd})
	assertView(" LIVE ", "new error")
	v.Update(tea.KeyMsg{Type: tea.KeyEsc})
	assertView("new error", "health check")
}

func TestInitialFilter(t *testing.T) {
	o, err := parseArgs([]string{"--live-demo", "--filter", "ORDERS"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	v := newViewer(o, nil)
	v.Update(streamBatch{events: []streamEvent{
		{entry: parseLog(`{"level":"info","message":"health check"}`)},
		{entry: parseLog(`{"level":"warn","message":"slow query","table":"orders"}`)},
	}})
	if screen := v.View(); !strings.Contains(screen, "slow query") || strings.Contains(screen, "health check") {
		t.Fatalf("initial filter not applied:\n%s", screen)
	}
	v.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if screen := v.View(); !strings.Contains(screen, "health check") {
		t.Fatalf("initial filter not cleared:\n%s", screen)
	}
}

func TestViewerInspectsSQLWithoutFillingLogList(t *testing.T) {
	// Arrange
	v := newViewer(options{app: "batch"}, nil)
	v.Update(tea.WindowSizeMsg{Width: 72, Height: 6})
	v.Update(streamBatch{events: []streamEvent{
		{entry: parseLog(`{"level":"info","sql":"SELECT older_statement"}`)},
		{entry: parseLog(`{"level":"warn","msg":"trace","rows":42,"sql":"WITH target AS (\n\tSELECT id\n\tFROM users\n)\nSELECT id FROM target"}`)},
	}})
	key := func(r rune) { v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}) }

	// Act
	logs := v.View()
	key('s')
	statement := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyDown})
	scrolled := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyLeft})
	older := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyEsc})
	key('v')

	// Assert
	if !strings.Contains(logs, "rows=42") || !strings.Contains(logs, "sql=[s SQL]") || strings.Contains(logs, "FROM users") {
		t.Fatalf("SQL should be collapsed in the log view:\n%s", logs)
	}
	if !strings.Contains(statement, "WITH target AS (") || !strings.Contains(statement, "\n    SELECT id") {
		t.Fatalf("SQL should retain line breaks and indentation:\n%s", statement)
	}
	if !strings.Contains(scrolled, "SELECT id FROM target") || !strings.Contains(older, "SELECT older_statement") {
		t.Fatalf("SQL scrolling or statement navigation failed:\n%s\n%s", scrolled, older)
	}
	if v.inspector != nil || !strings.Contains(v.View(), "FROM users") {
		t.Fatalf("Esc should return to logs, where raw mode shows the original SQL:\n%s", v.View())
	}
}

func TestViewerInspectsNestedSavedJSON(t *testing.T) {
	// Arrange
	v := newViewer(options{historyExecution: "run-1", initialQuery: "[batch]"}, nil)
	saved := parseLog(`{"level":"info","msg":"completed","stats":{"rows":2,"outcomes":["a","b"]}}`)
	saved.source = "[batch] "
	v.Update(streamBatch{ended: true, events: []streamEvent{
		{entry: saved},
		{entry: parseLog(`{"msg":"different container"}`)},
	}})

	// Act
	v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	screen := v.View()
	v.Update(tea.KeyMsg{Type: tea.KeyEsc})
	logs := v.View()

	// Assert
	if !strings.Contains(screen, "JSON  1/1") || !strings.Contains(screen, "[batch] completed") ||
		!strings.Contains(screen, "\n    \"rows\": 2,") || !strings.Contains(screen, "\n      \"b\"") {
		t.Fatalf("expected indented JSON with the container in the header:\n%s", screen)
	}
	if v.inspector != nil || !strings.Contains(logs, "[batch] completed") {
		t.Fatalf("Esc should restore the filtered log view:\n%s", logs)
	}
}

func TestPickerFilterAndBack(t *testing.T) {
	p := newPicker(context.Background(), "az", options{})
	p.Init()
	p.Update(choicesLoaded{key: p.currentReq().key(), rows: []choice{
		{name: "Development", id: "dev"}, {name: "Production", id: "prod"},
	}})
	key := func(typ tea.KeyType) { p.Update(tea.KeyMsg{Type: typ}) }
	key(tea.KeyDown)
	key(tea.KeyEnter)
	if p.subscription.id != "prod" || p.loading || !strings.Contains(p.View(), "Container Apps Jobs") {
		t.Fatalf("selected subscription %+v, loading %v", p.subscription, p.loading)
	}
	key(tea.KeyEnter)
	p.Update(choicesLoaded{key: p.currentReq().key(), rows: []choice{
		{name: "api", detail: "frontend"}, {name: "worker", detail: "backend"},
	}})
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("BACKEND")})
	if got := p.matches(); len(got) != 1 || got[0].name != "worker" {
		t.Fatalf("filtered choices = %+v", got)
	}
	key(tea.KeyEsc)
	if got := p.matches(); len(got) != 2 || p.subscription.id != "prod" {
		t.Fatalf("choices after clearing filter = %+v", got)
	}
	key(tea.KeyEsc)
	if p.kind != "" || p.subscription.id != "prod" {
		t.Fatalf("did not return to resource types: %+v", p.subscription)
	}
	key(tea.KeyEsc)
	if got := p.matches(); len(got) != 2 || p.subscription.id != "" {
		t.Fatalf("choices after going back = %+v", got)
	}
}

func TestJobPickerAndLogArgs(t *testing.T) {
	// Arrange
	p := newPicker(context.Background(), "", options{})
	defer p.closeLogs()
	p.subscription, p.kind, p.loading = choice{name: "Production", id: "prod"}, "jobs", false
	p.lists["jobs|prod"] = []choice{{name: "nightly", detail: "batch", containers: []string{"worker", "sidecar"}}}
	p.Update(tea.WindowSizeMsg{Width: 120, Height: 10})

	// Act & Assert: Enter streams the latest execution on the right.
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if screen := p.View(); !strings.Contains(screen, "nightly / batch / worker") {
		t.Fatalf("job live logs not shown in the right pane:\n%s", screen)
	}

	// Act & Assert: c switches the container, h opens the execution history.
	p.Update(tea.KeyMsg{Type: tea.KeyTab})
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if screen := p.View(); !strings.Contains(screen, "nightly / batch / sidecar") || !p.logFocus {
		t.Fatalf("container not switched (focus %v):\n%s", p.logFocus, screen)
	}
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if p.job.name != "nightly" || p.logView != nil || !p.loading {
		t.Fatalf("history not opened: job %+v, loading %v", p.job, p.loading)
	}
	p.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if p.job.name != "" || !p.splitView() {
		t.Fatalf("Esc should return to the job list: %+v", p.job)
	}

	o := options{job: true, app: "nightly", group: "batch", subscription: "prod", container: "sidecar"}
	want := []string{"containerapp", "job", "logs", "show", "--name=nightly", "--resource-group=batch", "--follow", "--format", "json", "--tail", "50", "--only-show-errors", "--subscription=prod", "--container=sidecar"}
	if got := o.azureArgs(); !slices.Equal(got, want) {
		t.Fatalf("job command = %v, want %v", got, want)
	}
}

func TestLivePickerShowsLogsInRightPane(t *testing.T) {
	// Arrange
	p := newPicker(context.Background(), "", options{})
	defer p.closeLogs()
	p.subscription, p.kind, p.loading = choice{name: "Production", id: "prod"}, "apps", false
	p.lists["apps|prod"] = []choice{{name: "api", detail: "frontend"}, {name: "worker", detail: "backend"}}
	p.Update(tea.WindowSizeMsg{Width: 100, Height: 10})
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p.Update(streamBatch{source: p.logView.events, events: []streamEvent{{entry: parseLog(`{"level":"error","msg":"boom"}`)}}})

	// Act: the list keeps focus, so the next app can be picked right away.
	p.Update(tea.KeyMsg{Type: tea.KeyDown})
	screen := p.View()
	p.Update(tea.KeyMsg{Type: tea.KeyTab})
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})

	// Assert
	if p.selected != 1 || !strings.Contains(screen, " *api") || !strings.Contains(screen, "│") || !strings.Contains(screen, "boom") {
		t.Fatalf("selected %d, screen:\n%s", p.selected, screen)
	}
	if !p.logFocus || p.logView.filter != 1 {
		t.Fatalf("Tab should move keys to the log pane: focus %v, filter %d", p.logFocus, p.logView.filter)
	}
}

func TestPickerShowsSavedExecutionsAndKeepsLogsWhenZooming(t *testing.T) {
	// Arrange: simulate the current execution API and the workspace on either side of a job replacement.
	az := filepath.Join(t.TempDir(), "az")
	if err := os.WriteFile(az, []byte(`#!/bin/sh
case "$1 $2 $3 $4" in
  'containerapp job logs show')
    echo 'ERROR: No executions found for this job' >&2
    exit 1 ;;
  'containerapp job execution list')
    echo '[{"name":"nightly-job-new1234","properties":{"status":"Succeeded","startTime":"2026-11-26T14:00:00Z"}}]' ;;
  'containerapp job show --name=nightly-job')
    echo '"/subscriptions/prod/resourceGroups/batch/providers/Microsoft.App/managedEnvironments/env"' ;;
  'containerapp env show --ids=/subscriptions/prod/resourceGroups/batch/providers/Microsoft.App/managedEnvironments/env')
    echo '{"workspace":"workspace-id","defaultDomain":"generated-env.region.azurecontainerapps.io"}' ;;
  'monitor log-analytics query --workspace=workspace-id')
    case "$6" in
      *'LogEnvironment in~ ("env", "generated-env")'*) ;;
      *) echo 'query must include the environment name stored in the logs' >&2; exit 1 ;;
    esac
    case "$6" in
      *'summarize FirstLog='*)
        echo '[{"Name":"nightly-job-new1234","FirstLog":"2026-11-26T14:01:00Z"},{"Name":"nightly-job-old1234","FirstLog":"2026-11-25T14:00:00Z"}]' ;;
      *'Replica == "nightly-job-old1234"'*)
        echo '[{"TimeGenerated":"2026-11-25T14:00:00Z","ContainerName":"batch","Replica":"nightly-job-old1234-replica1","Log":"pre-replacement output"}]' ;;
      *) exit 1 ;;
    esac ;;
  *) exit 1 ;;
esac
`), 0o700); err != nil {
		t.Fatal(err)
	}
	p := newPicker(context.Background(), az, options{cache: &diskCache{dir: t.TempDir()}})
	defer p.closeLogs()
	p.subscription, p.kind = choice{id: "prod"}, "jobs"
	p.lists["jobs|prod"] = []choice{{name: "nightly-job", detail: "batch"}}
	p.Update(tea.WindowSizeMsg{Width: 120, Height: 12})

	// Act: Enter falls back from live logs, then open an old run and expand its logs.
	_, live := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	commands := live().(tea.BatchMsg)
	p.Update(commands[0]())
	fallback := p.View()
	p.Update(commands[1]())
	stale := p.previewVersion
	_, delayed := p.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, staleRead := p.Update(stale)
	if staleRead != nil {
		t.Fatal("a previous selection must not start a preview")
	}
	_, read := p.Update(delayed())
	for read != nil {
		_, read = p.Update(read())
	}
	split := p.View()
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	full := p.View()
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})

	// Assert: the current run wins the duplicate and the older logs remain open on return.
	if !strings.Contains(fallback, "No live execution. Showing execution history.") {
		t.Fatalf("live fallback not shown:\n%s", fallback)
	}
	rows := p.matches()
	if len(rows) != 2 || !strings.HasSuffix(rows[0].detail, "Succeeded") || !strings.HasSuffix(rows[1].detail, "Saved logs") {
		t.Fatalf("merged history = %+v", rows)
	}
	if !strings.Contains(split, "pre-replacement output") || !strings.Contains(split, "│") ||
		!strings.Contains(full, "pre-replacement output") || strings.Contains(full, "│") {
		t.Fatalf("unexpected split or expanded view:\n%s\n%s", split, full)
	}
	if !strings.Contains(full, "[batch] [replica replica1]") {
		t.Fatalf("saved log source should identify the container and replica:\n%s", full)
	}
	if p.zoomed || p.logFocus || p.selected != 1 || !strings.Contains(p.View(), "pre-replacement output") {
		t.Fatalf("return to execution list lost the selection or logs:\n%s", p.View())
	}

	// Refresh the run list while a saved log is open.
	openedLogs := p.logView
	_, refresh := p.Update(tea.KeyMsg{Type: tea.KeyF5})
	_, duplicate := p.Update(tea.KeyMsg{Type: tea.KeyF5})
	if refresh == nil || duplicate != nil || !p.refreshing {
		t.Fatal("F5 should start one refresh while the request is in flight")
	}
	p.Update(choicesLoaded{key: p.currentReq().key(), rows: []choice{rows[1], rows[0]}})
	if p.selected != 0 || p.logView != openedLogs || p.refreshing {
		t.Fatal("refresh should keep the execution selected and its log view open")
	}
}

func TestPickerShowsCachedListWhileRefreshing(t *testing.T) {
	// Arrange: an earlier run saved the app list of this subscription.
	cache := &diskCache{dir: t.TempDir()}
	cachePut(cache, "apps|prod", choicesToCache([]choice{{name: "api", detail: "frontend"}, {name: "worker", detail: "backend"}}))
	p := newPicker(context.Background(), "az", options{cache: cache})
	p.subscription = choice{name: "Production", id: "prod"}
	p.Update(tea.KeyMsg{Type: tea.KeyDown})

	// Act: open Container Apps, move to worker, then Azure returns a newer list.
	p.Update(tea.KeyMsg{Type: tea.KeyUp})
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	shownAtOnce := p.matches()
	refreshing := p.refreshing
	p.Update(tea.KeyMsg{Type: tea.KeyDown})
	p.Update(choicesLoaded{key: "apps|prod", rows: []choice{
		{name: "admin", detail: "frontend"}, {name: "api", detail: "frontend"}, {name: "worker", detail: "backend"},
	}})

	// Assert
	if len(shownAtOnce) != 2 || p.loading || !refreshing {
		t.Fatalf("cached rows %+v, loading %v, refreshing %v", shownAtOnce, p.loading, refreshing)
	}
	if got := p.matches(); len(got) != 3 || got[p.selected].name != "worker" || p.refreshing {
		t.Fatalf("after refresh: rows %+v, selected %d, refreshing %v", got, p.selected, p.refreshing)
	}
	if saved, ok := cacheGet[[]cachedChoice](cache, "apps|prod", time.Hour); !ok || len(saved) != 3 {
		t.Fatalf("fresh list not saved: %+v", saved)
	}
}

func TestHistoryKeepsNewest(t *testing.T) {
	var h history
	for i := 0; i <= historyLines; i++ {
		h.add(logEntry{message: fmt.Sprint(i)})
	}
	if len(h.entries) != historyLines || h.entries[0].message != "1" {
		t.Fatalf("history length %d, oldest message %q", len(h.entries), h.entries[0].message)
	}
}

func TestAzureStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	t.Setenv("ACATAIL_TEST_AZ", "1")
	events := make(chan streamEvent, 1)
	err := streamAzure(ctx, os.Args[0], []string{"-test.run=^TestAzureHelper$"}, events)
	if err == nil || !strings.Contains(err.Error(), "after receiving logs: ERROR: test diagnostic") || strings.Contains(err.Error(), "WARNING") {
		t.Fatalf("stream error should show the error, not the extension warning: %v", err)
	}
	select {
	case got := <-events:
		if got.entry.level != warn || got.entry.message != "slow query" {
			t.Fatalf("unexpected stdout entry: %+v", got)
		}
	default:
		t.Fatal("no log was read from stdout")
	}
}

func TestAzureHelper(t *testing.T) {
	if os.Getenv("ACATAIL_TEST_AZ") != "1" {
		return
	}
	if os.Getenv("PYTHONUNBUFFERED") != "1" {
		os.Exit(2)
	}
	fmt.Fprintln(os.Stdout, `{"TimeStamp":"2026-11-26T14:00:15Z","Log":"{\"level\":\"warn\",\"msg\":\"slow query\"}"}`)
	fmt.Fprintln(os.Stderr, "WARNING: The behavior of this command has been altered by the following extension: containerapp")
	fmt.Fprintln(os.Stderr, "ERROR: test diagnostic")
	os.Exit(1)
}

func TestAppServicePickerStreamsAzureCLIWarnings(t *testing.T) {
	// Arrange
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	az := filepath.Join(t.TempDir(), "az")
	if err := os.WriteFile(az, []byte(`#!/bin/sh
case "$*" in
  "webapp list --subscription=sub-id --output json --only-show-errors")
    printf '%s\n' '[{"name":"shop","resourceGroup":"web"}]'
    ;;
  "webapp log tail --name=shop --resource-group=web --output=none --subscription=sub-id")
    [ "$AZURE_CORE_ONLY_SHOW_ERRORS" = false ] && [ "$AZURE_CORE_NO_COLOR" = true ] || exit 2
    printf '%s\n' 'WARNING: {"level":"info","message":"request complete"}' >&2
    printf '%s\n' 'ERROR: Log stream interrupted. Exiting live log stream.' >&2
    kill -STOP "$$"
    ;;
  *) exit 3 ;;
esac
`), 0o700); err != nil {
		t.Fatal(err)
	}
	p := newPicker(ctx, az, options{})
	defer p.closeLogs()
	p.subscription = choice{name: "Test", id: "sub-id"}
	p.selected = 2
	enter := tea.KeyMsg{Type: tea.KeyEnter}

	// Act
	_, load := p.Update(enter)
	p.Update(load())
	p.Update(enter)

	// Assert
	if p.logView == nil {
		t.Fatalf("App Service web app was not opened: %s", p.View())
	}
	wantPath := "/providers/Microsoft.Web/sites/shop/overview"
	if target, ok := p.portalTarget(); !ok || !strings.HasSuffix(target.url(), wantPath) || target != p.logView.portal {
		t.Fatalf("picker and viewer must link to the web app: %+v, %+v", target, p.logView.portal)
	}
	event := <-p.logView.events
	if event.err != nil || !event.entry.isJSON || event.entry.message != "request complete" {
		t.Fatalf("warning record should be parsed as an application log: %+v", event)
	}
	if event := <-p.logView.events; event.err == nil || !strings.Contains(event.err.Error(), "interrupted") {
		t.Fatalf("expected a stream interruption: %+v", event)
	}
}

func TestPickerTogglesFullWidthLiveLogs(t *testing.T) {
	// Arrange
	p := newPicker(context.Background(), demoAzure, options{})
	p.kind = appServiceKind
	v := newViewer(options{app: "shop", appService: true, initialQuery: "request"}, nil)
	v.embedded, v.inactive = true, true
	p.logView = v
	p.Update(tea.WindowSizeMsg{Width: 120, Height: 10})
	_, splitWidth := p.paneWidths()
	zoom := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}}

	// Act
	p.Update(tea.KeyMsg{Type: tea.KeyTab})
	p.Update(zoom)
	expanded := !p.splitView() && v.width == 120 && strings.Contains(p.View(), "z Split")
	p.Update(zoom)

	// Assert
	if !expanded || !p.splitView() || !p.logFocus || p.logView != v || v.width != splitWidth || v.query != "request" {
		t.Fatalf("zoom should resize the same live viewer and preserve its focus and filter")
	}
}

func TestAzureJSONRetriesConnectionReset(t *testing.T) {
	// Arrange
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	t.Setenv("ACATAIL_TEST_AZ_RETRY", filepath.Join(t.TempDir(), "attempted"))

	// Act
	got, err := azureList[string](ctx, os.Args[0], "-test.run=^TestAzureRetryHelper$", "--")

	// Assert
	if err != nil || !slices.Equal(got, []string{"ok"}) {
		t.Fatalf("azureList = %q, %v; want a retry to succeed after a connection reset", got, err)
	}
}

func TestAzureRetryHelper(t *testing.T) {
	marker := os.Getenv("ACATAIL_TEST_AZ_RETRY")
	if marker == "" {
		return
	}
	if _, err := os.Stat(marker); err != nil {
		_ = os.WriteFile(marker, nil, 0o600)
		fmt.Fprintln(os.Stderr, "ERROR: The command failed with an unexpected error. Here is the traceback:")
		fmt.Fprintln(os.Stderr, "ERROR: ('Connection aborted.', ConnectionResetError(54, 'Connection reset by peer'))")
		fmt.Fprintln(os.Stderr, "Traceback (most recent call last):")
		os.Exit(1)
	}
	fmt.Fprintln(os.Stdout, `["ok"]`)
	os.Exit(0)
}

func TestExecutionTimesShowFinishAndDuration(t *testing.T) {
	// Arrange
	start := time.Date(2026, 12, 1, 3, 0, 12, 0, time.UTC)
	finished, running, saved := execution{}, execution{}, execution{fromLogs: true}
	finished.Properties.Status, finished.Properties.StartTime, finished.Properties.EndTime = "Succeeded", start, start.Add(4*time.Minute+12*time.Second)
	running.Properties.Status, running.Properties.StartTime = "Running", start
	saved.Properties.Status, saved.Properties.StartTime, saved.Properties.EndTime = "Saved logs", start, start.Add(2*time.Hour+5*time.Minute)

	// Act
	finishedRow, finishedInfo := executionTimes(finished, start)
	runningRow, _ := executionTimes(running, start.Add(90*time.Second))
	savedRow, _ := executionTimes(saved, start)

	// Assert
	if finishedRow != "2026-12-01 03:00 UTC Succeeded (4m12s)" || !slices.Contains(finishedInfo, "Finished  2026-12-01 03:04:24 UTC") {
		t.Errorf("finished = %q, %q", finishedRow, finishedInfo)
	}
	if runningRow != "2026-12-01 03:00 UTC Running (1m30s so far)" {
		t.Errorf("running = %q", runningRow)
	}
	if savedRow != "2026-12-01 03:00 UTC Saved logs (~2h5m)" {
		t.Errorf("saved = %q", savedRow)
	}
}
