package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

var errNoLiveExecution = errors.New("no live execution found")

type streamEvent struct {
	entry logEntry
	err   error
}

func sendEvent(ctx context.Context, events chan<- streamEvent, event streamEvent) bool {
	select {
	case events <- event:
		return true
	case <-ctx.Done():
		return false
	}
}

func streamAzure(ctx context.Context, az string, args []string, events chan<- streamEvent) error {
	if az == demoAzure {
		return demoAzureStream(ctx, args, events)
	}
	cmd := exec.CommandContext(ctx, az, args...)
	// Azure CLI prints JSON through Python; a pipe otherwise buffers live output.
	cmd.Env = append(cmd.Environ(), "PYTHONUNBUFFERED=1")
	cmd.WaitDelay = 2 * time.Second
	var diagnostic stderrTail
	cmd.Stderr = &diagnostic
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open az log stream: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Azure CLI: %w", err)
	}
	// Stop the reader promptly on quit even if a descendant inherited the pipe.
	stop := context.AfterFunc(ctx, func() { _ = stdout.Close() })
	defer stop()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	receivedLog := false
	for scanner.Scan() {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		if !sendEvent(ctx, events, streamEvent{entry: parseLog(scanner.Text())}) {
			break
		}
		receivedLog = true
	}
	readErr := scanner.Err()
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	if readErr != nil {
		return fmt.Errorf("read az log stream: %w", readErr)
	}
	if waitErr != nil {
		phase := "az log stream failed before the first log"
		if receivedLog {
			phase = "az log stream failed after receiving logs"
		}
		if detail := azureDiagnostic(diagnostic.text); detail != "" {
			if len(args) >= 2 && args[0] == "containerapp" && args[1] == "job" &&
				(strings.Contains(detail, "No replicas found for execution") ||
					strings.Contains(detail, "No executions found for this job")) {
				return errNoLiveExecution
			}
			return fmt.Errorf("%s: %s", phase, detail)
		}
		return fmt.Errorf("%s: %w", phase, waitErr)
	}
	return nil
}

type stderrTail struct{ text string }

func (s *stderrTail) Write(p []byte) (int, error) {
	const limit = 4096
	if len(p) >= limit {
		s.text = string(p[len(p)-limit:])
	} else {
		s.text += string(p)
		if len(s.text) > limit {
			s.text = strings.Clone(s.text[len(s.text)-limit:])
		}
	}
	return len(p), nil
}

// azureDiagnostic picks the meaningful part of Azure CLI stderr. Extensions print
// WARNING lines even with --only-show-errors, and they would hide the real ERROR.
func azureDiagnostic(stderr string) string {
	var kept []string
	for line := range strings.SplitSeq(stderr, "\n") {
		line = strings.TrimSpace(line)
		// An unexpected CLI failure prints a Python traceback after the real
		// error; the traceback says nothing useful to a log viewer user.
		if strings.HasPrefix(line, "Traceback ") {
			break
		}
		if line != "" && !strings.HasPrefix(line, "WARNING:") &&
			!strings.HasPrefix(line, "ERROR: The command failed with an unexpected error") {
			kept = append(kept, line)
		}
	}
	msg := strings.Join(kept, " ")
	if msg == "" {
		msg = strings.TrimSpace(stderr)
	}
	return msg
}
