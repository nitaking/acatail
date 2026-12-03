// Command acatail is a terminal UI (TUI) for logs from Azure Container Apps,
// Container Apps Jobs, and App Service web apps.
//
// Follow live console logs, or open a completed job's logs from its
// execution history without writing a Log Analytics query. acatail uses the
// Azure CLI underneath, so sign in with `az login` before running it.
//
// Install:
//
//	go install github.com/nitaking/acatail@latest
//
// Run `acatail --help` for usage. See the README for details:
// https://github.com/nitaking/acatail
package main
