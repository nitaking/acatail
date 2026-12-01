# 2. Show pressed keys from acatail for screen recordings

- Status: Accepted
- Date: 2026-12-02

## Context

The README shows `docs/demo.gif`, recorded from `acatail --demo` with [VHS](https://github.com/charmbracelet/vhs) and `docs/demo.tape`. A TUI recording is hard to follow when viewers cannot see which keys were pressed, such as Enter to open a job or `s` to show SQL.

VHS records the terminal only. It has no built-in way to show keystrokes.

## Decision

acatail shows the pressed keys when the environment variable `ACATAIL_KEYCAST=1` is set.

- `withKeycast` in `main.go` wraps the top-level Bubble Tea model with `keycast` from `keycast.go`.
- The wrapper takes one row from the bottom of the screen and gives the rest to the wrapped model.
- It shows the last six keys, highlights the newest, and merges typed text such as `Failed` into one entry.
- `docs/demo.tape` sets the variable before it starts acatail.

## Consequences

- The keys on screen always match the input, however long each step takes during a recording.
- Without the variable, acatail behaves exactly as before.
- acatail carries about 100 lines that exist only for recordings. `TestKeycastShowsKeysBelowTheScreen` covers them.
- The variable is documented in the CHANGELOG and in `docs/demo.tape`, not in `acatail --help`, because users have no reason to set it.

## Alternatives considered

| Option | Why not |
| --- | --- |
| Draw key labels on the recording afterwards with ffmpeg `drawtext` | Each recording runs at a slightly different pace. A high-resolution test recording dropped frames and shifted later steps by seconds, so precomputed caption times drift. The ffmpeg build installed with Malt also lacks `drawtext`. |
| A desktop keystroke overlay such as KeyCastr with a screen recorder | Cannot be scripted. Recording again after a UI change would be manual work, which `docs/demo.tape` is meant to avoid. |
| No key display | Viewers would have to guess how each screen was reached. |
