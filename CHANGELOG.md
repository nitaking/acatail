# Changelog

All notable changes to azlogtail (formerly acatail) are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.9.0] - 2026-12-03

### Added

- Homebrew and Malt install `atail` as a shortcut for `azlogtail`.

## [0.8.0] - 2026-12-03

### Added

- Run `azlogtail cache reset` to delete cached data and remove the old default `acatail` cache directory if it is empty.

### Changed

- Use [`nitaking/azlogtail`](https://github.com/nitaking/azlogtail) as the repository and release URL. Existing Go module and aqua package names still work.
- Write new cache entries under `azlogtail` and read existing entries from the old `acatail` directory when needed. `AZLOGTAIL_CACHE_DIR`, `AZLOGTAIL_NO_UPDATE_CHECK`, and `AZLOGTAIL_KEYCAST` take precedence over their `ACATAIL_` equivalents.
- Use the `azlogtail` prefix for logs and screenshots saved by the new command.

## [0.7.0] - 2026-12-03

### Changed

- The command is now `azlogtail`. Existing `acatail` installations and settings still work. If you installed a release binary, run `acatail upgrade && acatail migrate` to add the new command. See the [migration instructions](https://github.com/nitaking/azlogtail#migrate-from-acatail) for package managers and Go.
- Press `z` while a log pane is focused to toggle full-width display, including for live logs.

### Added

- Select an App Service web app to follow live logs from its production slot, or open it directly with `azlogtail <app> -g <resource-group> --app-service`.

## [0.6.0] - 2026-12-03

### Added
- `y` copies the selected log, or the JSON, SQL, or raw text shown in its details.
- `p` copies the selected log and up to 50 matching logs before it as a Markdown prompt for an AI agent, with the app or job, resource group, subscription, execution, and active filters.
- `w` saves the logs that match the level and search to a file in the current directory.
- `Ctrl+S` copies a screenshot of the screen to the clipboard as a PNG image. Without a clipboard, such as over SSH, it saves the image to a file.
- `o` in a log view, and `Ctrl+O` in the lists, open the app, job, or subscription in the Azure portal. A job execution opens its job, because the portal has no documented link to a single execution.
- `--job` opens a job's live logs directly, and `--execution` opens the saved logs of one execution.
- `mise run demo` and `mise run dev` build acatail and run it.

### Changed
- Building acatail from source, including `go install`, needs Go 1.26 or later instead of Go 1.22. Go 1.26 is the oldest release the Go team still supports.
- Updated dependencies: bubbletea 1.3.10, bubbles 1.0.0, lipgloss 1.1.0, and x/ansi 0.12.0.

## [0.5.0] - 2026-12-02

### Added
- acatail checks GitHub for a newer release once a day and, when you quit, prints the upgrade command for the way it was installed (Homebrew, Malt, aqua, `go install`, or a release binary). Demo mode and development builds skip the check, and `ACATAIL_NO_UPDATE_CHECK=1` turns it off.
- `acatail upgrade` replaces a binary installed from GitHub Releases with the latest release after verifying it against `checksums.txt`. Binaries installed by a package manager are left to that manager.
- The job execution history shows each run's duration, and the preview shows its start time, finish time, and duration. Runs found only in saved logs show times from their first and last log, marked with `~`.
- Release archives carry build provenance attestations, which `gh attestation verify` can check.
- The README has a Features section and a Security and privacy section, and `SECURITY.md` explains how to report a vulnerability.
- CI runs `govulncheck` on every change and weekly, and Dependabot proposes updates to Go modules and GitHub Actions.

## [0.4.0] - 2026-12-02

### Added
- `--live-demo` opens one sample app's live logs, as `--demo` did before.
- The README shows a recording of `acatail --demo`. `docs/demo.tape` records it again with VHS, and `ACATAIL_KEYCAST=1` shows the pressed keys in the recording.
- After each release, CI installs it from GitHub Releases, Homebrew, aqua, and `go install`, and checks that `acatail --version` matches the tag.

### Changed
- `--demo` now opens the full picker against a built-in sample Azure: two subscriptions, eight Container Apps, and twelve Jobs with execution history, failed runs, runs found only in saved logs, multi-container output, and JSON and SQL log entries. It takes the same code paths as a real Azure session.

### Fixed
- Install verification also runs for prerelease tags and when the Homebrew tap update fails. In those cases only the Homebrew check is skipped.

## [0.3.1] - 2026-12-01

### Added
- The project is released under the MIT License, so pkg.go.dev shows its documentation.
- Command documentation for `go doc` and pkg.go.dev.
- Install instructions for aqua, using the registry in `aqua/registry.yaml`.
- GitHub Release notes are taken from the matching section of this changelog.
- Release, CI, and Go Reference badges in the README.
- The release workflow updates the Homebrew tap formula when `HOMEBREW_TAP_TOKEN` is configured.

### Changed
- CI tests on Go 1.22 and the latest stable Go.

## [0.3.0] - 2026-12-01

### Changed
- **Breaking:** the tool is renamed from `acalog` to `acatail`. The command, release archives, Go module path (`github.com/nitaking/acatail`), and cache directory use the new name. The `ACALOG_CACHE_DIR` environment variable is now `ACATAIL_CACHE_DIR`.
- The repository moved to `nitaking/acatail`. GitHub redirects the old URL.

### Added
- `--help` shows usage examples, and `--version` prints the release version.
- Press `?` in the app for keyboard shortcuts.
- The history view distinguishes an empty result from a failed query and from hitting the 1,000-line limit.
- The README compares acatail with Azure tools, observability platforms, and open-source terminal log viewers.

### Fixed
- CI runs on Linux only, so pull request checks no longer wait for macOS runners.

## [0.2.0] - 2026-12-01

### Added
- Execution history: move the cursor over a run to preview its saved logs, and press `F5` to refresh the list without closing open logs.
- Saved logs show the replica name when the log records one.
- Press `Enter` on a log entry to open it, then switch between formatted JSON, SQL with original line breaks, and the raw text.
- Long JSON `sql` fields fold in the JSON view; press `s` to read the SQL.
- `Space` / `u` page through details, `g` / `G` jump to the start or end, and `z` toggles full-width details.
- When the view is paused, the header shows how many logs arrived. Press `End` to return to the latest logs.
- Live log errors state whether the Azure CLI failed before or after the first log arrived.
- Installation via a Homebrew tap (`brew install nitaking/tap/acalog`), also usable with Malt.
- `mise run release` tags a release; `mise run release:build` builds archives locally.

### Changed
- When the latest execution has no live replica, the job's execution history opens automatically.

## [0.1.0] - 2026-12-01

### Added
- Interactive picker for subscriptions, Container Apps, and Container Apps Jobs.
- Live console logs with level filtering, text search, pause, and raw view.
- Execution history for jobs that reads saved console logs from Log Analytics, including runs that are missing from Azure's execution list after a job is recreated.
- Pretty-printed JSON and SQL views.
- Prebuilt binaries for macOS and Linux on amd64 and arm64, published from GitHub Actions with `checksums.txt`.

[Unreleased]: https://github.com/nitaking/azlogtail/compare/v0.9.0...HEAD
[0.9.0]: https://github.com/nitaking/azlogtail/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/nitaking/azlogtail/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/nitaking/azlogtail/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/nitaking/azlogtail/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/nitaking/azlogtail/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/nitaking/azlogtail/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/nitaking/azlogtail/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/nitaking/azlogtail/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/nitaking/azlogtail/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/nitaking/azlogtail/releases/tag/v0.1.0
