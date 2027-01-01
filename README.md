# saki

A single-binary Go agent you can point at local workspaces, HTTP/REST endpoints, and MCP servers—with a built-in terminal UI and a headless HTTP/SSE server for building custom UIs on top.

## Build

```bash
go build -o saki ./cmd/saki
```

## Quick Start

```bash
# Interactive TUI pointed at current directory
./saki

# Continue the most recent session (or by ID/prefix)
./saki -c
./saki -c <session-id>

# One-shot CLI run
./saki run --target . "summarize this repository"

# Headless HTTP/SSE server
./saki serve --port 17890 --target .
./saki serve --daemon --port 17890 --target .
./saki status
./saki stop
```

## Flags & Environment Variables

| Flag | Env Var | Default | Description |
| :--- | :--- | :--- | :--- |
| `--target` | `SAKI_TARGET` | `.` | Local directory target |
| `--provider` | `SAKI_PROVIDER` | `openai` | Provider (`openai`, `anthropic`, `gemini`, or custom) |
| `--model` | `SAKI_MODEL` | — | Model ID |
| `--base-url` | `SAKI_BASE_URL` | — | Custom provider base URL |
| `--http` | — | — | Optional HTTP/REST base URL target |
| `--mcp` | — | — | Optional MCP stdio server command |
| `--host` | — | `127.0.0.1` | HTTP server host (loopback only by default; use `0.0.0.0` for LAN access) |
| `--interface` | `SAKI_INTERFACE` | — | Egress interface for outbound API calls (multi-homed devices, e.g. `tun0`) |
| `--dns` | `SAKI_DNS` | — | DNS servers for outbound calls (comma-separated; by default system resolvers plus `1.1.1.1`/`8.8.8.8` fallbacks) |
| `--port` | `SAKI_PORT` | `17890` | HTTP server port |
| `-c`, `--continue` | — | — | Continue last session or specific session ID |
| `-v` | — | `false` | Verbose tool call output |
| `--daemon` | — | `false` | Run `serve` detached in background |
| `--unsafe` | `SAKI_UNSAFE` | `false` | **UNSAFE:** disable workspace-root scoping + human-in-the-loop approval — agent reads/writes any path with no prompt (use only in sandboxed/trusted environments) |

API keys are read from `SAKI_API_KEY`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, or `GEMINI_API_KEY` (`GOOGLE_API_KEY`). Custom providers also support `{ENV_VAR}` placeholders.

## TUI Controls & Commands

- `/provider` — Switch provider or add from 200+ OpenAI/Anthropic-compatible presets
- `/models` — Switch model or fetch/toggle models from the provider
- `/sessions` — Browse and resume saved sessions for the current directory
- `/compact` — Summarize older context now (auto-compaction also triggers at 85% of the configured context window; per-model/provider limits in `context.json`)
- `/settings` — Configure appearance (themes, blocky UI, `term_bg`), tools (Toolcall verbosity: `Exact` / `Verbose` / `Simplified`, Web search/fetch), and agent settings
- `/targets`, `/tools`, `/help`, `/exit`
- **Shortcuts**: `Alt+Enter` / `Ctrl+J` (newline), `Ctrl+E` (external editor), `Esc` 2x (cancel running prompt), `Ctrl+C` 2x (exit), mouse drag (select & copy).

## HTTP API (`saki serve`)

Start the headless HTTP/SSE daemon with `saki serve --port 17890 --target .` (or `--daemon` to detach). Any custom UI (web, desktop, or `saki --server http://127.0.0.1:17890`) can drive the agent over JSON + Server-Sent Events:

### Chat & Streaming
- `POST /v1/chat` — Run an agent turn. Send `{"session_id":"...","message":"...","stream":true,"images":[...]}` for SSE streaming (`delta`, `thinking`, `tool_call`, `tool_result`, `done`, `error`), or `"stream":false` for a single JSON response.
- `POST /v1/compact` — Compact the active session's context (`{"session_id":"..."}`).

### Sessions
- `GET /v1/sessions` — List active and persisted sessions for the target directory (with context usage).
- `GET /v1/sessions/{id}` — Fetch full session history and usage.
- `PATCH /v1/sessions/{id}` — Rename a session (`{"name":"..."}`).
- `DELETE /v1/sessions/{id}` — Delete a persisted session from disk.

### Workspace, Skills & Tools
- `GET /v1/files?q=&limit=200` — List workspace files and folders (git/build-aware, skipping `.git`, `node_modules`, `dist`, `build`, `target`, etc.) for `@` mention autocomplete.
- `GET /v1/skills` — List loaded skills for the target root.
- `GET /v1/targets` — List attached targets.
- `GET /v1/tools` & `POST /v1/tools` — List tools with enabled state; toggle via `tools.json` `disabled` map (enforced by the agent loop).

### Background Tasks
- `GET /v1/tasks` & `GET /v1/tasks/{id}` — List or inspect running/completed background shell tasks.
- `POST /v1/tasks/{id}/input` — Send stdin to a running task.
- `POST /v1/tasks/{id}/kill` — Terminate a running task.

### Providers, Models & Configuration
- `GET /v1/providers`, `POST /v1/providers`, `POST /v1/providers/switch`, `DELETE /v1/providers/{name}` — List, add/update, switch, or remove custom providers.
- `GET /v1/models` & `POST /v1/models` — List or switch the active model.
- `POST /v1/models/fetch` — Fetch available models from a provider's `/models` endpoint.
- `GET /v1/models/registry` & `POST /v1/models/registry` — Read or update per-model metadata (context window, capabilities).
- `GET /v1/settings` & `POST /v1/settings` — Read or update module settings (`settings.json`).
- `GET /v1/web` & `POST /v1/web` — Web search/fetch providers (`web.json`).
- `GET /v1/reasoning` & `POST /v1/reasoning` — Per-provider/model reasoning effort rules.
- `GET /v1/capabilities` & `POST /v1/capabilities` — Per-model multimodal flags.
- `GET /v1/sysprompt` & `POST /v1/sysprompt` — Structured `base`+`extra` system prompt (`sysprompt.json`).
- `GET /health` — Health check.

## Configuration & Storage

- `~/.config/saki/providers.json` — Custom providers
- `~/.config/saki/models.json` — Enabled models per provider
- `~/.config/saki/settings.json` — Module settings (Tools/Appearance/Agent categories in `/settings`; the Web section under Tools mirrors into `web.json` on save)
- `~/.config/saki/web.json` — Web search/fetch providers (keyless `duckduckgo`/`direct` by default; optional keyed `tinyfish`/`tavily`/`brave` — configure keys/base URLs under `/settings` → Tools → **Web search keys…**, keys may use `{ENV_VAR}` placeholders such as `{TINYFISH_API_KEY}`, expanded at runtime)
- `~/.config/saki/tools.json` — Per-tool disables (`{"disabled":{"<tool>":true}}`)
- `~/.config/saki/workspace_rules.json` — Persisted human-in-the-loop decisions for writes outside the workspace (per-directory `allow`/`deny` rules with granting workspace, source, timestamps, and hit counts; prompted in the TUI via quick-menu, or on stdin in `saki run`; migrates the former `outside_writes.json` on first save)
- `~/.config/saki/sysprompt.json` — Structured system prompt (`base` replaces the built-in prompt, `extra` is appended)
- `~/.config/saki/state.json` — Last active provider & model
- `~/.config/saki/context.json` — Context windows + auto-compaction trigger per provider/model (`{"models":{"<model-id>":{"context":131072,"trigger":0.85}}}` — model entries ignore provider; asked per provider at `/provider` setup with `128K`/`1M`/explicit-number parsing, 65K default; full transcript stays in the session dir, compacted view goes to `active_transcript.md`)
- `~/.config/saki/themes/*.json` — Custom theme palettes (supports `term_bg`, `block_bg`, `blocky`, `blocky_items`: `command`, `diff`, `user`, `model`, `all`)
- `~/.config/saki/modules/` — External executable modules (`--manifest`)
- `~/.saki/sessions/<YYYY-MM-DD>/chat-<HHMMSS>-<name>/` — Session history, `state.json`, `scratch/` (`$SCRATCH`), and `diffs/`
