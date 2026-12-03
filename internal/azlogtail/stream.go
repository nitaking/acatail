package azlogtail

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
	// A pipe otherwise buffers live output from the Azure CLI's Python process.
	cmd.Env = append(cmd.Environ(), "PYTHONUNBUFFERED=1")
	cmd.WaitDelay = 2 * time.Second
	appService := len(args) >= 3 && args[0] == "webapp" && args[1] == "log" && args[2] == "tail"
	var diagnostic stderrTail
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open az log stream: %w", err)
	}
	if appService {
		// az webapp log tail emits the stream as WARNING records on stderr.
		// Keep those records enabled even if the user's CLI defaults hide them.
		cmd.Env = append(cmd.Env, "AZURE_CORE_ONLY_SHOW_ERRORS=false", "AZURE_CORE_NO_COLOR=true")
		cmd.Stderr = cmd.Stdout
	} else {
		cmd.Stderr = &diagnostic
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
	var streamErr error
	for scanner.Scan() {
		line := scanner.Text()
		if appService {
			switch {
			case line == "ERROR: Log stream interrupted. Exiting live log stream.":
				streamErr = errors.New("App Service log stream was interrupted")
			case strings.HasPrefix(line, "Exception in thread ") && strings.HasSuffix(line, " (_get_log):"):
				streamErr = errors.New("Azure CLI's App Service log stream stopped unexpectedly")
			case strings.HasPrefix(line, "ERROR:"):
				_, _ = diagnostic.Write([]byte(line + "\n"))
				continue
			default:
				line = strings.TrimPrefix(line, "WARNING: ")
			}
			if streamErr != nil {
				break
			}
		}
		if line == "" {
			continue
		}
		if !sendEvent(ctx, events, streamEvent{entry: parseLog(line)}) {
			break
		}
		receivedLog = true
	}
	readErr := scanner.Err()
	if readErr != nil || streamErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	if streamErr != nil {
		return streamErr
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
