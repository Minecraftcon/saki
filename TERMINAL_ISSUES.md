# Terminal Breakage Issues

Documented rendering and layout bugs found in the `saki` TUI (`internal/tui/`).

## 1. Live tool results ignore terminal width and `Ctrl+O` state
- **Where:** `internal/tui/tui.go` (`handleAgentEvent`, `case "tool_result"`) and `internal/tui/components/toolview.go` (`FormatToolResultThemed`)
- **Cause:** `FormatToolResultThemed` hardcodes `width = 80` and `expanded = false`.
- **Impact:** On terminals narrower than 80 columns, diff blocks pad to 78–80 chars and wrap mid-box in `WrapStyledLines`. On wider terminals, they stay 80 columns until `recompose()` runs. Live `Ctrl+O` expansion state is also ignored until a resize/recompose.
- **Fix:** Call `FormatToolResultView` with the live screen width `w` and `ap.expanded`.

## 2. `clampRunes` slices inside ANSI escape sequences
- **Where:** `internal/tui/components/toolview.go` (`run_command` expanded view)
- **Cause:** `clampRunes(line, innerW)` counts `\033[...m` CSI escape sequences as visible characters and can truncate mid-sequence.
- **Impact:** Colored command output (`gcc`, `git diff`, `ls --color`) truncates prematurely with `…` or leaves broken escape sequences on the line.
- **Fix:** Use an ANSI-aware `clampANSI(s, innerW)` helper that ignores CSI escape sequences when counting visible width and appends `Reset` when truncating styled text.

## 3. Size-drift `Sync()` does not trigger `recompose()`
- **Where:** `internal/tui/components/screen.go` (`Render`) and `internal/tui/tui.go` (`draw`)
- **Cause:** `Render()` calls `s.Sync()` when `w != sv.lastW || h != sv.lastH`, but `ap.recompose()` only ran on `*tcell.EventResize`.
- **Impact:** If a resize event is missed (e.g. `incus exec`, SSH, Termux), `s.Sync()` redraws markdown and diff blocks wrapped for the previous terminal width.
- **Fix:** Track the last rendered width/height in `app.draw()` and call `ap.recompose()` whenever the screen dimensions change.

## 4. Parallel `tool_call` args overwrite `ap.lastArgs`
- **Where:** `internal/tui/tui.go` (`handleAgentEvent`, `case "tool_call"` / `case "tool_result"`)
- **Cause:** `ap.lastArgs` is a single field shared across all in-flight tool calls.
- **Impact:** When multiple tools run in parallel, `tool_result` formats with whichever `tool_call` arrived last (wrong path/line range) until `recompose()` rebuilds from `sess.Messages`.
- **Fix:** Store per-call arguments keyed by `ToolCall.ID` (with fallback to `ap.lastArgs`).
