# acalog

English · [日本語](README.ja.md)

`acalog` lets you read Azure Container Apps and Jobs console logs in your terminal. If an overnight job fails, open its execution history, pick the run, and inspect the error.

[Comparison](#comparison) · [Installation](#installation) · [Quick start](#quick-start) · [Usage](#usage) · [Development](#development)

## Comparison

**Pick an app or job, filter its logs, and open an event in the same terminal view.**

| Task | acalog | Azure CLI | Azure portal |
| --- | --- | --- | --- |
| Find a target | Pick a subscription, app, or job from a list | Pass resource names and other options to a command | Open the resource in a browser |
| Read back through live logs | Filter by level or keyword. New logs keep arriving when you pause the view. | Stream logs and filter them with a tool such as `grep` | Open the Log stream view |
| Read logs from a finished job | Open saved logs from the execution list without writing a query | Check the execution history with a command and query Log Analytics for saved logs | Use Execution History or the Logs view |
| Read long JSON or SQL | Open indented JSON or SQL with its original line breaks in a detail pane | Pipe output through a tool such as `jq` | Query JSON fields in the Logs view when needed |

Use Azure CLI when you need to script log processing. Use Log Analytics when you need to aggregate logs across apps.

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

### GitHub Releases

Download the archive for your platform and `checksums.txt` from [GitHub Releases](https://github.com/nitaking/acax/releases/latest). Builds are available for macOS and Linux on `amd64` and `arm64`.

For example, on an Apple Silicon Mac:

```sh
archive=acalog_darwin_arm64.tar.gz
grep -F "  $archive" checksums.txt | shasum -a 256 -c - &&
  tar -xzf "$archive"
./acalog --demo
```

On Linux, you can use `sha256sum -c -` in place of `shasum -a 256 -c -`. To run `acalog` from any directory, put the extracted binary somewhere on your `PATH`.

### Go

Go 1.22 or later can install a tagged release:

```sh
go install github.com/nitaking/acax@v0.2.0
acax --demo
```

Go names the installed command `acax` after the repository. Use `acax` in place of `acalog` in the examples below.

## Quick start

Run `acalog --demo` to explore with sample logs. To view your own logs, install the [Azure CLI](https://learn.microsoft.com/cli/azure/install-azure-cli) and sign in:

```sh
az login
acalog
```

Live job logs require the Azure CLI `containerapp` extension. Saved job logs require the `log-analytics` extension and read access to the corresponding workspace.

## Usage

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
