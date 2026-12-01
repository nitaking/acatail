# acalog — Azure Container Apps log viewer

English · [日本語](README.ja.md)

`acalog` is a terminal UI (TUI) for Azure Container Apps and Azure Container Apps Jobs logs. Follow live console logs, or open a completed job’s logs from its execution history without writing a Log Analytics query.

[Comparison](#comparison) · [Installation](#installation) · [Quick start](#quick-start) · [Usage](#usage) · [Development](#development)

## Comparison

Use acalog when you know which app or job to investigate but don’t yet know which log entry explains what happened.

| What you need to do | Use | Why |
| --- | --- | --- |
| Find out why a job failed | **acalog** | Move through the execution list to preview saved logs, filter for errors, and open the entry in the same terminal. No query to write. |
| See what an app is doing right now | **acalog** | Follow live logs and pause to read an entry. New logs keep arriving while you read. |
| Feed logs into a script or another command | **Azure CLI** | Stream logs to standard output and process them in a pipeline. |
| Check settings or metrics alongside logs | **Azure portal** | Open the resource, its metrics, and its logs in the browser. |
| Count errors across apps or group them by time | **Log Analytics** | Use Kusto Query Language (KQL) to query and aggregate across resources. |

If a job is recreated with the same name in the same environment, acalog can find runs from the last 30 days whose console logs remain in its Log Analytics workspace.

For a long log entry, open the details and switch between formatted JSON, SQL with its original line breaks, and the raw log. Closing the details takes you back to the same place in the list.

## Installation

### Homebrew or Malt

```sh
brew install nitaking/tap/acalog
```

On Homebrew versions that require explicit tap trust, run `brew trust nitaking/tap` first.

On macOS, [Malt](https://github.com/indaco/malt) can install from the same [tap](https://github.com/nitaking/homebrew-tap):

```sh
malt install nitaking/tap/acalog
```

Run `acalog --demo` to try it. To upgrade an existing Malt installation, refresh the tap first:

```sh
malt tap --refresh nitaking/tap
malt upgrade acalog
```

### Go

Go 1.22 or later can install a tagged release:

```sh
go install github.com/nitaking/acax@v0.2.0
acax --demo
```

Go names the installed command `acax` after the repository. Use `acax` in place of `acalog` in the examples below.

Prebuilt binaries for macOS and Linux are also available on [GitHub Releases](https://github.com/nitaking/acax/releases/latest).

## Quick start

Run `acalog --demo` to explore with sample logs. To view your own logs, install the [Azure CLI](https://learn.microsoft.com/cli/azure/install-azure-cli) and sign in:

```sh
az login
acalog
```

Live job logs require the Azure CLI `containerapp` extension. Saved job logs require the `log-analytics` extension and read access to the corresponding workspace.

## Usage

Run `acalog --help` for command-line options or `acalog --version` to check the installed version. Press `?` inside the app for keyboard shortcuts.

Type to filter the resource list, use the arrow keys to move, and press Enter to select. A Container App can also be opened directly:

```sh
acalog my-app -g my-resource-group --filter 'connection timeout'
```

In a job's execution history, move the cursor to preview that run's saved logs. Press Enter to move to the log pane. From there, use the arrow keys to select a log entry and Enter to open its details.

| Key | Action |
| --- | --- |
| `Tab` | Switch between the list and log panes |
| `F2` | Open the selected job's execution history |
| `h` | Open execution history from a job's live log pane |
| `F5` | Refresh the execution list without closing the open logs |
| `c` | Switch containers in a multi-container job's live log pane |
| `f` / `/` | Cycle log levels or search for text |
| `Space` / `End` | Pause or resume the view; jump back to the latest logs |
| `j` / `s` / `v` | View indented JSON, read the log's SQL field, or show the original log text |
| `z` | Toggle full-width display for saved logs or their details |
| `Esc` / `q` | Go back or clear the active filter; quit from the log pane with `q` |

In the detail view, use `j`, `s`, or `v` to see the same entry as JSON, SQL, or raw text. Press Space or `u` to page down or up. Press `g` or `Shift+g` to jump to the beginning or end.

The history view searches the last 30 days of saved console logs and loads up to 1,000 lines per execution. It can find executions missing from Azure's execution list if their console logs are still in the same Log Analytics workspace. Logs routed through Azure Monitor diagnostic settings are not supported by this history view.

The view distinguishes a query that returned no logs from a query that failed or reached the 1,000-line limit.

## Development

Use [mise](https://mise.jdx.dev/) to install the Go version pinned in `mise.toml`.

```sh
mise install
mise exec -- go test ./...
mise exec -- go build -o acalog .
./acalog --demo
```

### Releasing a new version

Run `mise run release:build` to build the archives and checksums locally.

1. Check out the commit already on `origin/main`. You need permission to push tags to `nitaking/acax`.
2. Run `mise run release -- v0.2.1`, substituting an unused version. The task tests the code and pushes the tag. GitHub Actions publishes the four platform archives and `checksums.txt`.
3. Update the release URLs and SHA-256 values in the [tap formula](https://github.com/nitaking/homebrew-tap/blob/main/Formula/acalog.rb). This step is separate from the release workflow.
