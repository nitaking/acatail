package azlogtail

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestDemoWalksFromSubscriptionToSavedJobLogs(t *testing.T) {
	// Arrange
	demoSlow = false
	t.Cleanup(func() { demoSlow = true })
	ctx := context.Background()
	sub := demoSubscriptions[0]
	var failedJob demoJob
	var failedRun demoRun
	for _, j := range sub.jobs {
		for _, run := range j.executions(time.Now().UTC()) {
			if run.status == "Failed" && failedRun.name == "" {
				failedJob, failedRun = j, run
			}
		}
	}
	o := options{subscription: sub.id, app: failedJob.name, group: failedJob.group, job: true}

	// Act: the same calls the picker makes, answered by the demo Azure.
	subs, subsErr := listSubscriptions(ctx, demoAzure)
	jobs, jobsErr := listResources(ctx, demoAzure, sub.id, "jobs")
	runs, runsErr := listExecutions(ctx, demoAzure, o)
	o.historyExecution = failedRun.name
	events := make(chan streamEvent, historyLines)
	historyErr := streamHistory(ctx, demoAzure, o, events)
	close(events)

	// Assert
	if err := errors.Join(subsErr, jobsErr, runsErr, historyErr); err != nil {
		t.Fatal(err)
	}
	if len(subs) < 2 || subs[0].id != sub.id || len(jobs) < 10 {
		t.Fatalf("subscriptions %d (first %q), jobs %d", len(subs), subs[0].id, len(jobs))
	}
	statuses := map[string]bool{}
	for _, run := range runs {
		status, _, _ := strings.Cut(run.detail[strings.LastIndex(run.detail, "UTC ")+4:], " (")
		statuses[status] = true
	}
	if !statuses["Failed"] || !statuses["Saved logs"] {
		t.Fatalf("executions should include failed runs and runs found only in saved logs: %v", statuses)
	}
	var sawSQL, sawError bool
	for e := range events {
		sawSQL = sawSQL || e.entry.sql != ""
		sawError = sawError || e.entry.level == failure || strings.Contains(e.entry.raw, "Error")
	}
	if !sawError || (!sawSQL && failedJob.profile != "etl" && failedJob.profile != "ml") {
		t.Fatalf("saved logs of %s: error %v, SQL %v", failedRun.name, sawError, sawSQL)
	}
}

func TestDemoLiveLogs(t *testing.T) {
	// Arrange
	demoSlow = false
	t.Cleanup(func() { demoSlow = true })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := demoSubscriptions[0].id
	follow := func(args ...string) ([]logEntry, error) {
		events := make(chan streamEvent, 50)
		err := streamAzure(ctx, demoAzure, append(args, "--subscription="+sub), events)
		close(events)
		var got []logEntry
		for e := range events {
			got = append(got, e.entry)
		}
		return got, err
	}

	// Act: a full channel blocks the stream, so cancel once the backlog is read.
	time.AfterFunc(time.Second, cancel)
	app, appErr := follow("containerapp", "logs", "show", "--name=order-api")
	ctx, cancel = context.WithCancel(context.Background())
	_, finishedErr := follow("containerapp", "job", "logs", "show", "--name=daily-invoice")
	time.AfterFunc(time.Second, cancel)
	sidecar, sidecarErr := follow("containerapp", "job", "logs", "show", "--name=warehouse-etl", "--container=metrics-sidecar")

	// Assert
	if appErr != nil || len(app) != 50 {
		t.Fatalf("app backlog: %d lines, %v", len(app), appErr)
	}
	if !errors.Is(finishedErr, errNoLiveExecution) {
		t.Fatalf("a job with no running execution should report it: %v", finishedErr)
	}
	if sidecarErr != nil || len(sidecar) == 0 {
		t.Fatalf("sidecar backlog: %d lines, %v", len(sidecar), sidecarErr)
	}
	for _, e := range sidecar {
		if strings.Contains(e.raw, " etl.") || strings.Contains(e.raw, `"msg"`) {
			t.Fatalf("--container should keep only the sidecar's lines: %q", e.raw)
		}
	}
}

func TestKeycastShowsKeysBelowTheScreen(t *testing.T) {
	// Arrange
	v := newViewer(options{app: "api"}, nil)
	k := &keycast{inner: v}

	// Act
	k.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	k.Update(tea.KeyMsg{Type: tea.KeyEnter})
	for _, r := range "fail" {
		k.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	lines := strings.Split(ansi.Strip(k.View()), "\n")

	// Assert
	if v.height != 9 || len(lines) != 10 {
		t.Fatalf("the key line should take one row: inner height %d, lines %d", v.height, len(lines))
	}
	if last := lines[len(lines)-1]; !strings.Contains(last, "⏎ Enter") || !strings.Contains(last, " fail ") {
		t.Fatalf("typed text should be one key entry: %q", last)
	}
}
