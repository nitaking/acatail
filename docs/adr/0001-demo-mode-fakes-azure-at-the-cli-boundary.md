# 1. Demo mode fakes Azure at the Azure CLI boundary

- Status: Accepted
- Date: 2026-12-02

## Context

`acatail --demo` should let people try acatail without an Azure account. It is also the source of the README recording, so it has to show the main features: the resource picker, job execution history, and saved logs with JSON and SQL.

The earlier demo streamed four fixed lines into the log viewer. It bypassed the picker and the history code, so it could not show them, and it could drift from what a real session does.

acatail talks to Azure only through the Azure CLI, and it runs `az` in two places:

| Function | File | Use |
| --- | --- | --- |
| `azureOutput` | `picker.go` | One call that returns JSON: subscriptions, apps, jobs, executions, workspace lookups, Log Analytics queries |
| `streamAzure` | `stream.go` | `az containerapp [job] logs show --follow` for live logs |

Every caller passes the path of the `az` executable down to these two functions.

## Decision

In demo mode, the `az` path is the constant `demoAzure`. `azureOutput` and `streamAzure` check for it first and answer from generated data in `demo.go` instead of starting a process.

- The fake reads the same arguments the real CLI would receive, including the KQL text of Log Analytics queries.
- It returns the same JSON shapes and the same errors, such as `errNoLiveExecution` for a job with no running execution.
- The data is generated from fixed seeds, so execution names stay the same across calls in one session.
- An Azure CLI call the fake does not know fails with `'acatail --demo' does not simulate 'az …'`.

`--live-demo` uses the same fake for one app's live logs.

## Consequences

- The demo takes the same code paths as a real session above the two functions: listing, caching, KQL building, JSON decoding, sorting, and the views. A change to those paths shows up in the demo.
- **Anyone who adds a new Azure CLI call must also teach `demoAzureJSON` or `demoAzureStream` to answer it.** Otherwise the demo fails with the "does not simulate" error. `TestDemoWalksFromSubscriptionToSavedJobLogs` and `TestDemoLiveLogs` cover the current calls.
- Production code has two extra `if az == demoAzure` checks.
- The fake answers by matching argument text. Renaming a flag or reshaping a query may need a matching change in `demo.go`.

## Alternatives considered

| Option | Why not |
| --- | --- |
| Replace the `az` path with a Go interface | Every function that takes `az` would change signature, for no gain over the two checks. |
| Ship a fake `az` executable, or re-run acatail as one | Needs a second binary or a hidden subcommand, process handling per platform, and is slower to start. |
| Replay recorded Azure CLI output | Real recordings would leak tenant data, and fixed timestamps would age out of the 30-day saved-log window. |
| Keep a separate demo-only viewer | This is what the earlier demo did, and it could not show the picker or the history. |
