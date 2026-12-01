package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	runtimeDebug "runtime/debug"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/pflag"
)

var releaseVersion string // set by the release build

func version() string {
	if releaseVersion != "" {
		return releaseVersion
	}
	if info, ok := runtimeDebug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

type options struct {
	app, group, subscription, revision, replica, container string
	initialQuery                                           string
	historyExecution                                       string
	demo                                                   bool
	job                                                    bool
	showVersion                                            bool
	cache                                                  *diskCache // nil in demo mode
}

func parseArgs(args []string, output io.Writer) (options, error) {
	var o options
	flags := pflag.NewFlagSet("acatail", pflag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVarP(&o.group, "resource-group", "g", "", "Azure resource group (required)")
	flags.StringVar(&o.subscription, "subscription", "", "Azure subscription name or ID")
	flags.StringVar(&o.revision, "revision", "", "Target revision")
	flags.StringVar(&o.replica, "replica", "", "Target replica")
	flags.StringVar(&o.container, "container", "", "Target container")
	flags.StringVar(&o.initialQuery, "filter", "", "Show logs containing this text (case-insensitive)")
	flags.BoolVar(&o.demo, "demo", false, "Try with sample logs without Azure CLI")
	help := flags.BoolP("help", "h", false, "Show help")
	flags.BoolVar(&o.showVersion, "version", false, "Print the installed version")
	flags.Usage = func() {
		fmt.Fprintln(output, `acatail — Browse Azure Container Apps and Jobs console logs

Usage: acatail [--filter text]
       acatail <app> -g <resource-group> [flags]
       acatail --demo [--filter text]

Examples:
  acatail --demo                              Try sample logs without Azure
  acatail                                     Choose an app or job after az login
  acatail my-app -g my-group --filter timeout   Open an app's logs directly

In the interactive view, press ? for keyboard shortcuts.
Saved job logs require Log Analytics.

Flags:`)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return o, err
	}
	if *help {
		flags.Usage()
		return o, pflag.ErrHelp
	}
	if o.showVersion {
		return o, nil
	}
	pickerFlags := 0
	if flags.Changed("filter") {
		pickerFlags++
	}
	if flags.NArg() == 0 {
		if o.demo && flags.NFlag() == pickerFlags+1 {
			o.app, o.group = "demo", "local"
			return o, nil
		}
		if !flags.Changed("demo") && flags.NFlag() == pickerFlags {
			return o, nil
		}
	}
	if o.demo || flags.NArg() != 1 || flags.Arg(0) == "" || o.group == "" {
		flags.Usage()
		return o, errors.New("specify an app and resource group, or use --demo with an optional --filter")
	}
	o.app = flags.Arg(0)
	return o, nil
}

func (o options) azureArgs() []string {
	args := []string{"containerapp"}
	if o.job {
		args = append(args, "job")
	}
	args = append(args, "logs", "show", "--name="+o.app, "--resource-group="+o.group, "--follow")
	if !o.job {
		args = append(args, "--type", "console")
	}
	args = append(args, "--format", "json", "--tail", "50", "--only-show-errors")
	for _, arg := range []struct{ name, value string }{
		{"subscription", o.subscription}, {"revision", o.revision}, {"replica", o.replica}, {"container", o.container},
	} {
		if arg.value != "" {
			args = append(args, "--"+arg.name+"="+arg.value)
		}
	}
	return args
}

func run(args []string) error {
	o, err := parseArgs(args, os.Stderr)
	if errors.Is(err, pflag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if o.showVersion {
		fmt.Printf("acatail %s\n", version())
		return nil
	}
	var az string
	if !o.demo {
		o.cache = openCache()
		az, err = exec.LookPath("az")
		if err != nil {
			return errors.New("Azure CLI (az) not found; install it and run az login, or try acatail --demo")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if o.app == "" {
		p := newPicker(ctx, az, o)
		defer p.closeLogs()
		_, err := tea.NewProgram(p, tea.WithAltScreen()).Run()
		return err
	}
	v, closeLogs := startLogs(ctx, az, o)
	defer closeLogs()
	_, err = tea.NewProgram(v, tea.WithAltScreen()).Run()
	if err != nil {
		return err
	}
	return v.streamErr
}

func startLogs(ctx context.Context, az string, o options) (*viewer, func()) {
	ctx, cancel := context.WithCancel(ctx)
	events := make(chan streamEvent, 128)
	go func() {
		defer close(events)
		if o.demo {
			streamDemo(ctx, events)
		} else {
			var err error
			if o.historyExecution != "" {
				err = streamHistory(ctx, az, o, events)
			} else {
				err = streamAzure(ctx, az, o.azureArgs(), events)
			}
			if err != nil {
				sendEvent(ctx, events, streamEvent{err: err})
			}
		}
	}()
	return newViewer(o, events), cancel
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "acatail:", terminalText(err.Error()))
		os.Exit(1)
	}
}

func streamDemo(ctx context.Context, events chan<- streamEvent) {
	samples := []string{
		`{"level":"info","message":"GET /health 200"}`,
		`{"severity":"warning","message":"slow query (850 ms)","table":"orders"}`,
		`{"level":"error","message":"database connection timeout"}`,
		`plain text without a log level`,
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for i := 0; ; i++ {
		e := parseLog(samples[i%len(samples)])
		e.timestamp = time.Now().UTC().Format("15:04:05")
		if !sendEvent(ctx, events, streamEvent{entry: e}) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
