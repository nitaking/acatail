package azlogtail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	runtimeDebug "runtime/debug"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/pflag"
)

var releaseVersion string // set by the release build

const commandName, legacyName = "azlogtail", "acatail"

func renamedEnv(suffix string) string {
	if value, ok := os.LookupEnv("AZLOGTAIL_" + suffix); ok {
		return value
	}
	return os.Getenv("ACATAIL_" + suffix)
}

func invokedName() string {
	if filepath.Base(os.Args[0]) == legacyName {
		return legacyName
	}
	return commandName
}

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
	demo                                                   bool // browse generated Azure resources
	liveDemo                                               bool // follow one generated app's live logs
	job                                                    bool
	appService                                             bool
	showVersion                                            bool
	upgrade                                                bool       // replace this binary with the latest release
	cache                                                  *diskCache // nil in demo mode
}

func parseArgs(args []string, output io.Writer) (options, error) {
	var o options
	flags := pflag.NewFlagSet(commandName, pflag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVarP(&o.group, "resource-group", "g", "", "Azure resource group (required)")
	flags.StringVar(&o.subscription, "subscription", "", "Azure subscription name or ID")
	flags.StringVar(&o.revision, "revision", "", "Target revision")
	flags.StringVar(&o.replica, "replica", "", "Target replica")
	flags.StringVar(&o.container, "container", "", "Target container")
	flags.BoolVar(&o.job, "job", false, "Open a Container Apps job's live logs instead of an app's")
	flags.BoolVar(&o.appService, "app-service", false, "Open an App Service web app's live logs")
	flags.StringVar(&o.historyExecution, "execution", "", "Open the saved logs of this job execution")
	flags.StringVar(&o.initialQuery, "filter", "", "Show logs containing this text (case-insensitive)")
	flags.BoolVar(&o.demo, "demo", false, "Browse sample resources and logs without Azure")
	flags.BoolVar(&o.liveDemo, "live-demo", false, "Follow a sample app's live logs without Azure")
	help := flags.BoolP("help", "h", false, "Show help")
	flags.BoolVar(&o.showVersion, "version", false, "Print the installed version")
	flags.Usage = func() {
		fmt.Fprintln(output, `azlogtail — Browse logs from Azure Container Apps, Jobs, and App Service

Usage: azlogtail [--filter text]
       azlogtail <app> -g <resource-group> [flags]
       azlogtail <job> -g <resource-group> --job [--execution name] [flags]
       azlogtail <web-app> -g <resource-group> --app-service [flags]
       azlogtail --demo | --live-demo [--filter text]
       azlogtail cache reset
       azlogtail upgrade

Examples:
  azlogtail --demo                              Browse sample resources without Azure
  azlogtail --live-demo                         Follow a sample app's live logs without Azure
  azlogtail                                     Choose a resource after az login
  azlogtail my-app -g my-group --filter timeout  Open an app's logs directly
  azlogtail my-job -g my-group --execution my-job-x1y2z3
                                                Open a job execution's saved logs
  azlogtail cache reset                         Clear local cache entries
  azlogtail upgrade                             Upgrade a binary installed from GitHub Releases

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
	if flags.NArg() == 1 && flags.Arg(0) == "upgrade" && flags.NFlag() == 0 {
		o.upgrade = true
		return o, nil
	}
	pickerFlags := 0
	if flags.Changed("filter") {
		pickerFlags++
	}
	demoFlags := 0
	for _, name := range []string{"demo", "live-demo"} {
		if flags.Changed(name) {
			demoFlags++
		}
	}
	if flags.NArg() == 0 && flags.NFlag() == pickerFlags+demoFlags && demoFlags <= 1 {
		if o.liveDemo {
			o = liveDemoOptions(o)
		}
		return o, nil
	}
	if demoFlags > 0 || flags.NArg() != 1 || flags.Arg(0) == "" || o.group == "" {
		flags.Usage()
		return o, errors.New("specify an app and resource group, or use --demo or --live-demo with an optional --filter")
	}
	o.app = flags.Arg(0)
	if o.appService && (o.job || flags.Changed("execution") || flags.Changed("revision") ||
		flags.Changed("replica") || flags.Changed("container")) {
		return o, errors.New("--app-service cannot be used with --job, --execution, --revision, --replica or --container")
	}
	if o.historyExecution != "" {
		o.job = true
	}
	return o, nil
}

func (o options) azureArgs() []string {
	if o.appService {
		args := []string{"webapp", "log", "tail", "--name=" + o.app, "--resource-group=" + o.group, "--output=none"}
		if o.subscription != "" {
			args = append(args, "--subscription="+o.subscription)
		}
		return args
	}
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
	name := invokedName()
	if (len(args) == 1 && args[0] == "cache") ||
		(len(args) == 2 && args[0] == "cache" && (args[1] == "--help" || args[1] == "-h")) {
		fmt.Printf("Usage: %s cache reset\n\nClear local cache entries so the next launch fetches fresh data.\n", name)
		return nil
	}
	if len(args) == 2 && args[0] == "cache" && args[1] == "reset" {
		if err := openCache().reset(); err != nil {
			return fmt.Errorf("reset cache: %w", err)
		}
		fmt.Println("Cache reset. Lists will be fetched again on the next launch.")
		return nil
	}
	if name == legacyName && len(args) == 1 && args[0] == "migrate" {
		return migrate(os.Stdout)
	}
	o, err := parseArgs(args, os.Stderr)
	if errors.Is(err, pflag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if o.showVersion {
		fmt.Printf("%s %s\n", name, version())
		return nil
	}
	if o.upgrade {
		return upgrade(context.Background(), githubReleases, version(), os.Stdout)
	}
	az := demoAzure
	if !o.demo && !o.liveDemo {
		o.cache = openCache()
		az, err = exec.LookPath("az")
		if err != nil {
			return errors.New("Azure CLI (az) not found; install it and run az login, or try azlogtail --demo")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Printed after the TUI closes, so the notice stays on the terminal.
	update := checkForUpdate(ctx, o.cache, version(), githubReleases.latestURL)
	defer func() {
		if notice := <-update; notice != "" {
			fmt.Fprintln(os.Stderr, notice)
		}
	}()
	if name == legacyName {
		defer func() { fmt.Fprintln(os.Stderr, migrationNotice(currentInstall())) }()
	}
	if o.app == "" {
		p := newPicker(ctx, az, o)
		defer p.closeLogs()
		_, err := tea.NewProgram(withKeycast(withShell(p)), tea.WithAltScreen()).Run()
		return err
	}
	if o.historyExecution != "" && !subscriptionGUID.MatchString(o.subscription) {
		// Saved-log queries match the job's resource ID, which needs the subscription ID.
		if o.subscription, err = subscriptionID(ctx, az, o.subscription); err != nil {
			return fmt.Errorf("find subscription: %w", err)
		}
	}
	v, closeLogs := startLogs(ctx, az, o)
	defer closeLogs()
	_, err = tea.NewProgram(withKeycast(withShell(v)), tea.WithAltScreen()).Run()
	if err != nil {
		return err
	}
	return v.streamErr
}

// withKeycast shows pressed keys at the bottom when AZLOGTAIL_KEYCAST=1, for
// screen recordings.
func withKeycast(m tea.Model) tea.Model {
	if renamedEnv("KEYCAST") != "1" {
		return m
	}
	return &keycast{inner: m}
}

func startLogs(ctx context.Context, az string, o options) (*viewer, func()) {
	ctx, cancel := context.WithCancel(ctx)
	events := make(chan streamEvent, 128)
	go func() {
		defer close(events)
		var err error
		if o.historyExecution != "" {
			err = streamHistory(ctx, az, o, events)
		} else {
			err = streamAzure(ctx, az, o.azureArgs(), events)
		}
		if err != nil {
			sendEvent(ctx, events, streamEvent{err: err})
		}
	}()
	v := newViewer(o, events)
	v.az = az
	return v, cancel
}

// Main runs the CLI for both command names.
func Main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, invokedName()+":", terminalText(err.Error()))
		os.Exit(1)
	}
}
