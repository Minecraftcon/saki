---
name: saki
description: Master reference for the saki Go agent binary — config files and black magic, providers/models, vision, reasoning (think mode), themes, web search, tools/targets, sessions, TUI frontend, slash commands, skills, headless HTTP API, and build/install. Use whenever the user asks to configure, theme, debug, extend, or operate saki itself.
---

# saki — complete operator/model reference

`saki` is a single-binary Go autonomous agent (v0.1.0, zero external Go
dependencies for the core binary) that can be pointed at a local directory, an
HTTP/REST endpoint, and/or MCP servers, with a built-in TUI, a one-shot CLI
("passive") mode, and a headless HTTP/SSE server for custom frontends.

When the user asks anything about configuring or operating saki, **read the
relevant section below before answering or editing config files by hand**, and
prefer the built-in UIs (`/provider`, `/models`, `/vision`, `/reasoning`,
`/settings`) over hand-editing JSON when guiding the user. When editing config
for them, use the exact file paths, keys, and formats below — never invent keys.

---

## 1. Execution modes & subcommands

```bash
saki                                  # TUI (interactive) on the current directory
saki tui --target /path/to/project    # explicit TUI
saki run --target . "summarize this"  # passive/one-shot: run one prompt, print transcript, exit
saki -c                               # TUI resuming the most recent session for this directory
saki -c <session-id-or-prefix>        # resume a specific session
saki serve --port 17890 --target .     # headless HTTP/SSE server (foreground)
saki serve --daemon --port 17890       # detached server
saki status                           # daemon/server status
saki stop                             # stop the daemon
saki version                          # prints: saki 0.1.0
saki run -v --target . "..."          # passive run with verbose tool output
```

- `tui`, `serve`, `run` are subcommands; bare `saki` defaults to `tui`.
- In `run` (passive) mode the agent loop, tool gating, sessions, and config are
  identical to the TUI — only the frontend differs (no interactive prompts).
  A finished passive run prints a resumable session id, e.g.
  `[session: cli-1797792770 — resume with: saki -c cli-1797792770]`.
- `-v` (or `tools.verbose` in settings) turns on verbose tool-call rendering
  (`-> tool(args)` / `<- result`); default is compact (`Read file`, `Ran …`).

### Flags and environment

| Flag | Env var | Default | Notes |
|---|---|---|---|
| `--target` | `SAKI_TARGET` | `.` | Local workspace root (all file/shell tools are scoped to it) |
| `--provider` | `SAKI_PROVIDER` | `openai` | `openai`, `anthropic`, `gemini`, or a custom provider name from `providers.json` |
| `--model` | `SAKI_MODEL` | per-provider | openai→`gpt-4o-mini`, anthropic→`claude-sonnet-4-20250514`, gemini→`gemini-2.5-flash` |
| `--base-url` | `SAKI_BASE_URL` | — | Custom OpenAI/Anthropic-compatible endpoint |
| `--http` | — | — | Attach an HTTP/REST target at this base URL |
| `--mcp` | — | — | Attach an MCP stdio server command, e.g. `--mcp "npx -y some-mcp-server"` |
| `--host` | `SAKI_HOST` | `127.0.0.1` | `serve` bind host |
| `--port` | `SAKI_PORT` | `17890` | `serve` port |
| `-c`, `--continue` | — | — | Continue last session (no value) or by ID/prefix |
| `-v` | — | `false` | Verbose tool output |
| `--daemon` | — | `false` | Detached `serve` |
| `--unsafe` | `SAKI_UNSAFE` (`1/true/yes/on`) | `false` | **UNSAFE:** disables workspace-root scoping *and* the HIL outside-write gate — reads/writes anywhere, no prompt, no rules consulted/persisted. Mode gating still applies (writes need edit mode). For sandboxed/trusted runs only; in `serve` mode it exposes the same power to any API caller |

Precedence for provider/model: CLI flag > env var > `state.json` (last selection,
only when neither flag nor env is set) > built-in default. API key resolution:
`SAKI_API_KEY`, else `OPENAI_API_KEY` / `ANTHROPIC_API_KEY` /
`GEMINI_API_KEY` (falls back to `GOOGLE_API_KEY`).

---

## 2. Agent loop modes (inspect → edit → done)

Every user prompt starts in **inspect** mode. Tool availability is gated by mode:

- **inspect**: `read_file`, `list_dir`, `grep_search`, `run_command`,
  `manage_task`, `web` (+ synthetic `enter_edit_mode`, `finish_response`, and
  `set_session_name` on the first message). Writes are blocked by a runtime
  guard, not just by omission.
- **edit**: everything above plus `write_file`, `multi_replace_in_file`, and any
  HTTP/MCP target tools. (`list_dir` is dropped in edit mode when `run_command`
  is available — discovery belongs in inspect.)
- The model calls `enter_edit_mode(goal)` to unlock edits; `finish_response(text)`
  ends the loop with the final answer (plain text without tool calls also ends it).
- `set_session_name` is offered until the session has a name; the model must
  title the session (2–5 words) from the first user message.
- Mode + goal persist in the session (`session.json` / `state.json`) and are
  emitted as `mode` events to TUI/SSE frontends.

### Tools inventory

| Tool | Target | What it does |
|---|---|---|
| `read_file` | local | Read text (64 KB cap, truncation notice). Non-text files are detected by content (NUL sniff + `file -b`), not extension, and return `non-text file (<size> bytes): <file-type>`. Images return image content **only if the active model is multimodal** (see §7). |
| `write_file` | local | Create/overwrite a file (edit mode only) |
| `multi_replace_in_file` | local | All-or-nothing exact-text replacements (edit mode only); fails atomically naming the misses |
| `list_dir` | local | List a directory (inspect; hidden in edit when shell available) |
| `grep_search` | local | ripgrep (`rg`) if present, else system grep; default `max_results` from `tools.max_results` setting (50) |
| `run_command` | local | Shell command in a real PTY inside the target root. See §2.1 timeouts |
| `manage_task` | local | `list` / `status` / `send_input` (text + keycodes) / `kill` background PTY tasks |
| `web` | web | Unified search/fetch, see §10 |
| `http_request` | http | Custom HTTP/REST & webhook calls to the `--http` base URL (edit mode) |
| MCP tools | mcp | Whatever the attached MCP stdio server advertises (`initialize`, `tools/list`, `tools/call` under the hood; edit mode) |

#### 2.1 `run_command` timeouts & background tasks

- Omitting `timeout_seconds`: foreground window = `tools.default_timeout_s`
  (default **5 s**, clamped 1–30; `agent.auto_background=false` forces the full
  30 s). On timeout the command is **not killed** — it auto-backgrounds as a PTY
  task and the agent is freed immediately; a `<system type="notification">`
  message is injected when it finishes.
- Explicit `timeout_seconds` blocks up to 30 s (up to 1800 s with
  `wait_for_output=true`).
- **Output cap (42 KB):** foreground results over 42 KB are truncated
  head+tail with a `... (truncated: … full output saved to <path>) ...` marker;
  the complete output is written to the session **output folder**
  (`<session_dir>/output/output-<ts>-<seq>.log`, beside `tasks/`; falls back
  to `$TMPDIR/saki-output` outside a session). Backgrounded-task inline
  output is likewise capped, with the full stream in its `log_file`.
- `$SCRATCH` is exported into every `run_command` environment, pointing at the
  active session's scratch directory (see §11).
- Task output logs live in `<session_dir>/tasks/<task_id>.log`; inspect with
  `manage_task status` (tail lines) or `read_file`.

#### 2.2 Writing outside the workspace (human-in-the-loop)

`write_file` / `multi_replace_in_file` may target paths **outside** the target
root (absolute paths or `../…`): reads stay root-scoped, writes go through an
approval gate in `LocalTarget.resolveForWrite`:

1. **Persisted rule** (`~/.config/saki/workspace_rules.json`, formerly
   `outside_writes.json` — auto-migrated on first save after upgrade):

   ```json
   {
     "version": 1,
     "rules": [{
       "workspace": "/abs/target/root/that/was/active",
       "dir": "/abs/outside/dir",
       "decision": "allow",
       "source": "tui-quickmenu",
       "created_at": "2026-12-21T00:41:00Z",
       "updated_at": "2026-12-21T00:41:00Z",
       "hits": 2,
       "last_used_at": "2026-12-21T00:42:10Z",
       "last_path": "/abs/outside/dir/file.txt"
     }]
   }
   ```

   `dir` is the destination's parent at decision time; the rule applies to
   that directory and everything under it (longest matching dir wins;
   workspace-match is **not** required — `workspace` is audit metadata
   recording where it was granted). `hits`/`last_used_at`/`last_path` update
   on every ruled write. A match skips prompting entirely.
2. **Live prompt** (no rule): TUI shows the `OutsideWriteQuickMenu` under the
   chatbox (same QuickMenu component family as `/reasoning`): **Yes** /
   **No** (safe default selection) / **Don't ask again, Yes** /
   **Don't ask again, No** (`↑`/`↓` or `j`/`k` choose, `1`–`4` jump-confirm,
   `Enter`/`Space` confirm, `Esc` = No). In passive `saki run` mode the same
   four choices are prompted on **stdin** (`1/2/3/4`, `y/n/ya/na`; Enter/EOF = No).
   `serve` mode installs no approver, so outside writes deny by default.
3. **Don’t-ask-again** verdicts persist the directory rule immediately; the
   human's choice is also echoed to the transcript (`outside write <path> -> …`).
   Denials surface to the model as a normal tool error
   (`write outside workspace denied by human-in-the-loop approval: …`) — the
   agent should report it, not retry around it via shell tricks.

Delete rules by editing `workspace_rules.json` (or flip one by re-approving:
newest `Remember` for a directory replaces its previous decision).
**`--unsafe` / `SAKI_UNSAFE=1` bypasses this entire section** (and root
scoping for reads): no prompt, no rule lookup, no hit recording.

---

## 3. Config directory map (the “black magic”)

All user config lives in **`~/.config/saki/`** (created on demand;
`$XDG_CONFIG_HOME/saki` when `XDG_CONFIG_HOME` is set). Sessions live separately
under `~/.saki/sessions/` (§11). Precedence reminders: files below are read at
startup unless noted “live”.

| File | Purpose | Read when |
|---|---|---|
| `providers.json` | Custom LLM providers | startup (+ `/provider` edits save immediately) |
| `models.json` | Enabled models per provider | startup (saved by `/models`) |
| `state.json` | Last active provider+model | startup (saved on every switch) |
| `settings.json` | Flat TUI/module settings key→value | TUI startup; some keys also read live (web, tools) |
| `web.json` | Web search/fetch providers + keys | **live** (re-read on every `web` call) |
| `tools.json` | Per-tool disable overrides | **live** (re-read each agent run) |
| `sysprompt.json` | Structured system prompt `base`+`extra` | startup |
| `reasoning.json` | Think-mode effort rules per provider/model | startup + on `/reasoning` save |
| `capabilities.json` | Per-model multimodal (vision) overrides | session setup / `/vision` save |
| `workspace_rules.json` | Persisted human-in-the-loop outside-workspace write decisions (“don’t ask again”) with audit metadata (granting workspace, source, timestamps, hit counts) | **live** (loaded before every outside write) |
| `context.json` | Context-window sizes + auto-compaction trigger per provider/model (see §9) | **live** (re-read at every compaction check) |
| `themes/*.json` | Custom TUI themes | lazy-load; theme picker rescans |
| `modules/` | External executable module manifests (`--manifest`) | startup |

### 3.1 `{ENV_VAR}` placeholders (applies everywhere keys appear)

Any string in `providers.json` / `web.json` (API keys, base URLs) may contain
`{VAR_NAME}` placeholders, expanded with `os.Getenv` at use time
(`config.ExpandEnvVars`). This is how keys like `{TINYFISH_API_KEY}` or
`{OPENAI_API_KEY}` should be stored — never commit real keys. **Footgun:** if
the env var is unset in the environment saki itself was launched from, the
placeholder stays literal; the web tool detects this after expansion and
returns an explicit “…placeholder … was not expanded — set the … environment
variable…” error instead of sending a bogus credential.

### 3.2 `providers.json` — custom providers

```json
{
  "NVIDIA NIM": {
    "name": "NVIDIA NIM",
    "kind": "openai",
    "base_url": "https://integrate.api.nvidia.com/v1",
    "api_key": "{NVIDIA_API_KEY}"
  },
  "My Claude proxy": {
    "name": "My Claude proxy",
    "kind": "anthropic",
    "base_url": "https://proxy.example.com",
    "api_key": "sk-ant-..."
  }
}
```

- `kind`: `openai` (default, OpenAI-compatible chat completions) or `anthropic`.
- Built-in provider names without an entry here: `openai`, `anthropic`, `gemini`
  (dispatched by `llm.NewProvider`); anything else must exist in this file.
- Manage via `/provider` in the TUI (see §5), by editing this file, or via
  `DELETE /v1/providers/{name}`.

### 3.3 `models.json`, `state.json`

```json
// models.json — provider -> enabled model IDs (picker order)
{ "NVIDIA NIM": ["nvidia/nemotron-3.5-super-vl-120b-a12b"], "openai": ["gpt-4o-mini"] }

// state.json — restored on next launch when no flag/env overrides
{ "provider": "NVIDIA NIM", "model": "nvidia/nemotron-3.5-super-vl-120b-a12b" }
```

`models.json` may be created empty by older versions — `/models` → “Manage /
fetch models” (custom providers) re-fetches `GET <base_url>/models` and lets
the user multi-toggle; selections persist here and `state.json` tracks the
active pair.

### 3.4 `settings.json` — every key

Flat `map[string]any`, edited via `/settings` (categories: Appearance, Tools,
Agent, plus any module-registered categories). String-valued numeric keys are
stored as **strings**.

| Key | Type (default) | Category | Effect |
|---|---|---|---|
| `appearance.theme` | select (`default`) | Appearance | Theme name; picker live-reloads custom themes + shows previews |
| `markdown.enabled` | bool (`true`) | Appearance | Glamour markdown rendering of assistant text |
| `spinner.enabled` | bool (`true`) | Appearance | Braille spinner / playful status line |
| `appearance.show_reasoning` | bool (`true`) | Appearance | Show reasoning blocks in transcript |
| `appearance.live_tty_lines` | string (`"5"`) | Appearance | Tail lines shown in live/background TTY blocks |
| `appearance.term_bg` | color (`""`) | Appearance | Split-terminal pane background, `#rrggbb` (e.g. `#1a1b26`); empty = terminal default. Edited via the touch colour picker in `/settings` (SV square + hue strip below it; drag/slider + Save/Clear buttons). Cells with their own bg keep it |
| `appearance.blocky` | bool (`false`) | Appearance | Render OpenCode-style solid shaded blocks (`▌` bar + tinted surface) instead of `┌─/│/└─` boxes; overrides theme default when set |
| `appearance.blocky_items` | string (`"command,diff,user,model"`) | Appearance | Comma-separated elements rendered as blocks (`command`, `diff`, `user`, `model`, or `all`) |
| `tools.verbosity` | select (`Exact`) | Tools | Toolcall verbosity: `Exact` (grouped `Read X files, Wrote Y files`), `Verbose` (every call inline, same as `-v`), or `Simplified` (shimmer `Working Ns >` + `└─ N Thoughts, N Reads...` + turn-end `Context Used:` footer) |
| `tools.default_timeout_s` | string (`"5"`) | Tools | `run_command` foreground window before auto-background (1–30) |
| `tools.max_results` | string (`"50"`) | Tools | Default `grep_search` result cap |
| `tools.max_diff_lines` | string (`"20"`) | Tools | Collapsed diff preview line cap |
| `agent.auto_background` | bool (`true`) | Agent | `false` → `run_command` uses the full 30 s blocking cap instead of backgrounding at the default timeout |
| `agent.load_skills` | bool (`true`) | Agent | Load `AGENTS.md` + skills index into the system prompt (startup) |
| `agent.max_turns` | string (unset = unlimited) | Agent | Manual key (not shown in the browser): caps agent loop turns when present/parseable in the TUI |
| `web.search_provider` | select (`duckduckgo`) | Tools (Web section) | Default search provider; mirrored to `web.json` |
| `web.fetch_provider` | select (`direct`) | Tools (Web section) | Default fetch provider; mirrored to `web.json` |
| `web.<name>_key` / `web.<name>_base_url` | string (`""`) | Tools (Web section, via keys form) | Per-provider key/base URL; mirrored to `web.json` on save |

### 3.5 `web.json`

```json
{
  "search_provider": "tinyfish",
  "fetch_provider": "direct",
  "providers": {
    "tinyfish": { "api_key": "{TINYFISH_API_KEY}" },
    "tavily":   { "api_key": "{TAVILY_API_KEY}", "base_url": "https://api.tavily.com/search" },
    "brave":    { "api_key": "{BRAVE_API_KEY}" }
  }
}
```

See §10 for provider endpoints and semantics.

### 3.6 `tools.json` — disabling tools

```json
{ "disabled": { "web": true, "run_command": false } }
```

Enforced in the agent loop when tools are assembled each run (live — takes
effect without restart; also writable via `POST /v1/tools`). `GET /v1/tools`
merges registry tools with their enabled state. Synthetic tools
(`finish_response`, `enter_edit_mode`, `set_session_name`) are not listed here.

### 3.7 `sysprompt.json` — system prompt black magic

```json
{ "base": "You are saki, …custom core prompt…", "extra": "Always answer in …" }
```

Effective prompt construction at startup:

1. `base` if non-empty (**replaces** the built-in prompt, including its
   `<system>`-tag rule — losing that rule is the usual footgun), else built-in.
2. `extra` appended (blank-line separated) when non-empty.
3. Skills/AGENTS.md context appended last (unless `agent.load_skills=false`).

Built-in prompt contract worth preserving in a custom `base`: instructions
wrapped in XML-style tags such as `<system type="notification">…</system>` in
user-role messages are system instructions/notifications, never user prose.

### 3.8 `reasoning.json` — think mode (see also §8)

```json
{
  "providers": { "NVIDIA NIM": { "enabled": true, "effort": "high", "levels": ["low", "medium", "high"] } },
  "models":    { "nvidia/nemotron-3.5-super-vl-120b-a12b": { "enabled": true, "effort": "medium" } }
}
```

### 3.9 `capabilities.json` — vision (see also §7)

```json
{ "models": { "nvidia/nemotron-3.5-super-vl-120b-a12b": { "multimodal": true } } }
```

---

## 4. Frontend (TUI) — full explanation

Layout: scrolling transcript (user blocks, markdown assistant text, reasoning
blocks, compact/verbose tool lines, diff blocks, live TTY blocks), a braille
spinner + status line while running (playful statuses like “pondering”, or the
active edit goal), an optional tip bar, quick-menus mounted **below** (or
above) the chatbox, and the prompt input at the bottom. **Under the chatbox**
(bottom extra row) sits a persistent status line: the *short* model name on
the left (vendor prefix dropped, middle-truncated to dynamically fit the
terminal width) and context usage right-aligned —
`7.2% · 4.7k/65k tokens` — counting the **active (compacted) transcript**
when compacted, the main transcript otherwise (cached estimate, recomputed
when the session grows/compacts/switches model).

Screen rendering is diff-based tcell with automatic resize-drift recovery
(lost resize events trigger recompose + `Sync()`); `Ctrl+L` forces a full
recompose/redraw. Markdown uses glamour wrapped to real terminal width
(`markdown.enabled` to disable). Collapsed diffs / tool results respect
`tools.max_diff_lines`; `Ctrl+O` toggles expanded (verbose-equivalent) view.

### 4.1 Slash commands (typing `/` shows suggestions downward)

Suggestions filter live as you type, drawn **downward** under the prompt:
`> /name desc` is the active selection, others are prefixed `-`, with a
`({N} more commands ...)` footer past `{N} > 4`. `↑`/`↓` navigate, `Tab`
autocompletes the selection, `Enter` runs it. With no suggestions active,
`↑`/`↓` cycle prompt history (current draft is preserved/restored).

| Command | What it does |
|---|---|
| `/provider` | Switch LLM provider; `+ Add new` opens the provider form (preset catalog of 200+ OpenAI/Anthropic-compatible endpoints, or manual Name/Base/Kind), prompts API key with an env hint (e.g. `{OPENAI_API_KEY}`), fetches models, multi-selects which to enable, then picks the model to activate. Saves `providers.json`/`models.json`/`state.json`. |
| `/models` | Switch active model for the current provider; for custom providers, `+ Manage / fetch models` refetches `<base>/models` and multi-toggles (pre-checked = currently enabled). |
| `/reasoning` | Think-mode quick-menu under the chatbox (see §8). |
| `/vision` | Multimodal on/off quick-menu for the active model (see §7). |
| `/sessions` | List sessions **for the current directory** (name + local timestamp); picking one resumes it and replays its full transcript. |
| `/settings` | Module settings browser by category — Appearance (theme picker with live previews + custom-theme reload, markdown, spinner, reasoning visibility, live TTY lines), Tools (verbose, timeouts, result caps, diff lines, **Web Search section**), Agent (auto-background, skills loading). `Esc` goes back a level / exits. **There is no `/web` command** — web settings live in Tools. |
| `/targets` | List attached targets with tool counts. |
| `/tools` | List available tools with descriptions (post-disable filtering applies next run). |
| `/help` | Print all commands. |
| `/exit`, `/quit` | Quit (also `Ctrl+C` ×2). |

### 4.2 Prompt editing & global shortcuts

| Keys | Action |
|---|---|
| `Enter` | Send prompt (inserts newline while a bracketed paste is in flight) |
| `Ctrl+J`, `Alt+Enter` | Insert newline without sending |
| `↑` / `↓` | Slash-suggestion navigation, else prompt history |
| `←` / `→` | Move cursor in input (mid-line insert supported) |
| `Home`, `Ctrl+A` | Jump to start of input |
| `End` | Jump to end of input |
| `Ctrl+U` | Delete from cursor to start |
| `Ctrl+K` | Delete from cursor to end |
| `Ctrl+W` | Delete previous word |
| `Tab` | Complete selected slash suggestion |
| `Ctrl+E` | Suspend TUI, edit prompt in `$EDITOR`, resume |
| `Ctrl+O` | Toggle expanded tool-result/diff view |
| `Ctrl+L` | Full recompose + screen sync (fix rendering drift) |
| `PgUp` / `PgDn` | Scroll transcript (10 lines) |
| `Esc` ×2 (within 2 s) | Cancel the running prompt (first press arms a hint; the window expires so a stray later `Esc` won't cancel) |
| `Ctrl+C` ×2 (within 2 s) | Cancel run, then exit. `Ctrl+Shift+C` is copy, **not** exit (Shift modifier is explicitly ignored) |
| Mouse drag | Select text to copy |
| Paste | Bracketed paste: multi-line pastes insert newlines instead of auto-sending mid-paste |

### 4.3 Pickers, forms, quick-menus

- **PickOne** (providers, models, sessions, settings): type to filter/search,
  `↑`/`↓` navigate, `Enter` confirm, `Esc` cancel/back.
- **PickMany** (model enablement): `Space` toggles, `Enter` confirms the set,
  `Esc` cancels. Currently enabled items start pre-checked.
- **Field** (forms): single-line input, `Esc`/`Ctrl+C` cancels the whole form.
- **Quick-menus** (non-modal, under/above chatbox — rendered while idle *and* mid-run; the HIL outside-write approval (§2.2) only appears mid-run):
  `/reasoning` meter —
  `Space` enable/disable, `←`/`→` (or `h`/`l`) effort level, `m` toggles
  provider↔model scope, `Enter` save, `Esc` cancel (meter greys out when
  disabled); `/vision` — `Space` toggle multimodal, `Enter` save, `Esc` cancel.

### 4.4 Tool-result rendering

- Default (compact): one line per call/result — `Read <file>`,
  `Inspected <file>` (non-text), `Wrote/Edited <file>` with diff block,
  `Ran <cmd>` (live TTY tail while running), `Checked …`; plumbing tools
  (`set_session_name`, `finish_response`, `enter_edit_mode`) are hidden.
- `-v` / `tools.verbose`: full `-> tool(args)` / `<- result` output.
- Background-task blocks show id, elapsed, status, command, and the last
  `appearance.live_tty_lines` output lines (collapsed: latest line only;
  `(... earlier lines)` marker when truncated) — the live stream keeps writing
  underneath; timeout/finish notices arrive as separate transcript messages,
  never replacing the running command's block.

---

## 5. Provider & model management (how-to)

Built-in kinds: `openai` (OpenAI, Ollama, vLLM, NVIDIA NIM, … anything
OpenAI-compatible via custom entry), `anthropic` (Claude + Anthropic-compatible
proxies), `gemini` (Google, native client). `--provider name` accepts built-in
names or any `name` present in `providers.json`.

Typical flows:

1. **Add a keyed preset** (recommended): `/provider` → `+ Add new` → pick from
   the 200+ preset catalog (OpenAI, Anthropic, Gemini-OpenAI-compat, NVIDIA
   NIM `https://integrate.api.nvidia.com/v1`, OpenRouter, Groq, Together,
   Fireworks, DeepSeek, Mistral, xAI, Perplexity, Cerebras, SambaNova, Cohere,
   Mistral, Replicate, HuggingFace, Cloudflare, GitHub Models, and
   Anthropic-compatible variants…) → API key field (hint shows the conventional
   env var; paste a literal or a `{VAR}` placeholder) → **context-window
   prompt** (`128K`/`1M`/`128000`, Enter = 65K default, Esc skips; persisted
   per-provider in `context.json`, drives auto-compaction) → models
   auto-fetched from `<base>/models` → toggle the ones to enable → lands on
   model picker.
2. **Add fully custom**: `/provider` → `+ Custom (manual)` → Name, API Base,
   Kind (`openai`/`anthropic`), API key. If model fetch fails, type models
   comma-separated manually.
3. **Switch**: `/provider` → pick name → pick model. Persists to `state.json`.
4. **Edit by hand**: changes to `providers.json`/`models.json` are picked up on
   next launch; delete a custom provider by removing its entry or
   `DELETE /v1/providers/{name}` (404 when absent).
5. **Headless one-shot**: `SAKI_PROVIDER="NVIDIA NIM" SAKI_MODEL=nvidia/... SAKI_API_KEY=… saki run "…"`,
   or flags `--provider/--model/--base-url`. For custom providers in passive
   mode, set `SAKI_BASE_URL` (and `SAKI_API_KEY`) — `state.json` restore only
   applies to provider+model names, with env/flags taking precedence.

Key-hint conventions in forms: openai→`{OPENAI_API_KEY}`,
anthropic→`{ANTHROPIC_API_KEY}`, gemini→`{GEMINI_API_KEY}` (matched by kind/name).

---

## 6. Themes — creating your own

Built-ins: `default`, `opencode-dark` (blocky), `nord`, `catppuccin`, `opencode-carbon` (blocky), `colorblind`, `ember`.
Select via `/settings` → Appearance → Theme (picker shows live previews and
rescans custom themes each open), or set `appearance.theme` in `settings.json`.

Custom themes are JSON files in **`~/.config/saki/themes/*.json`**. A custom
theme **shadows a built-in of the same `name`**. Rules:

- `name` required, no `/` or `\`.
- Required colors: `grad_from`, `grad_to`, `dim`, `bold`, `accent`, `error`.
- Optional: `border` (defaults to dim color), `diff_add_fg`, `diff_add_bg`,
  `diff_del_fg`, `diff_del_bg` (each falls back to the `default` theme
  individually), `term_bg` (terminal pane background), `block_bg` (base
  blocky surface background; if omitted, blends `term_bg` toward `accent`),
  `blocky` (`bool`), `blocky_items` (`["command", "diff", "user", "model"]`
  or `["all"]`), `glamour` (`"dark"` default; glamour style name).
- Blocky surfaces: `user` blocks tint `block_bg` toward `accent`, `command`
  blocks (including live streaming TTY) darken slightly as a code well, and
  `model` / `diff` blocks use `block_bg`. Every command/diff renders in its
  own spaced block with ANSI-aware wrapping (`WrapANSI`).
- Color formats: `"#rrggbb"`, `"rrggbb"`, `"#rgb"`, or `[r, g, b]` (0–255).
  Foreground/background ANSI is generated from these — theme files contain
  **no** raw ANSI escapes and no terminal-background overrides (foregrounds only).

Worked example (`~/.config/saki/themes/rainbow.json` style):

```json
{
  "name": "rainbow",
  "grad_from": "#FF6E8C",
  "grad_to": "#6ED2FF",
  "dim": "#8A8FA3",
  "bold": "#FAFAFF",
  "accent": "#7DF0C8",
  "border": "#8E7CC3",
  "error": "#FF6B6B",
  "diff_add_fg": "#9ECE9E",
  "diff_add_bg": "#1E2B1E",
  "diff_del_fg": "#E58AA5",
  "diff_del_bg": "#2E1B24",
  "glamour": "dark"
}
```

After dropping a file in: reopen the theme picker (it rescans) or restart saki.
Invalid files are skipped with the parse error surfaced by the loader (missing
required color / bad color format) — fix the JSON, don't rename built-ins'
fields. Two more ready-to-paste palettes in the same shape: `candy` (grad
`#FF94CE`→`#8CECE0`, cotton-candy pink accent, aqua border) and `romantic`
(grad `#F498B2`→`#F8D2C8`, warm rose accent/border) — drop them in as files
named by their `"name"` value; they are examples to copy, not built-ins.

---

## 7. Vision / multimodal models (on/off)

Per-model capability, stored in `capabilities.json`:

```json
{ "models": { "<model-id>": { "multimodal": true } } }
```

- **Explicit override wins.** With no entry, `GuessMultimodal` heuristics apply:
  model name contains `-vl`, `_vl`, `vision`, `gpt-4o`, `gpt-4.1`, `gemini`,
  `claude-3`, `claude-4`, `pixtral`, or `llava` → multimodal.
- **Toggle in UI:** `/vision` opens the quick-menu for the **active model**
  (`Space` toggle, `Enter` save, `Esc` cancel) and writes `capabilities.json`.
  There is no `/image` command — enable the model, then let the agent
  `read_file` an image: when (and only when) the active model is multimodal,
  `read_file` on an image file returns real image content to the model instead
  of the `non-text file (…): PNG image data` stub.
- API: `GET|POST /v1/capabilities`.
- If the model/provider rejects images despite the flag, flip it off — guessing
  wrong in either direction is a config state, not a crash: missing capability
  surfaces as the provider's own "unknown variant image" style error in the
  tool result.

---

## 8. Reasoning / think mode configuration

`reasoning.json` holds per-provider and per-model rules:

```json
{
  "providers": {
    "NVIDIA NIM": { "enabled": true, "effort": "high", "levels": ["low", "medium", "high"] }
  },
  "models": {
    "nvidia/nemotron-3.5-super-vl-120b-a12b": { "enabled": false }
  }
}
```

- Rule fields: `enabled`, `effort` (active level), `levels` (progressive
  ladder; standard names `none < low < medium < high < xhigh < max`).
  `levels` omitted → default `["low","medium","high"]`.
- **Resolution:** model rule beats provider rule; a rule present but disabled
  means reasoning control off for that scope (effort sent as empty/default).
  At startup the resolved effort is applied to the agent; saving in the UI
  re-applies immediately.
- **UI:** `/reasoning` mounts the meter quick-menu under the chatbox:
  `Space` enable/disable (meter greys when disabled), `←`/`→` or `h`/`l` move
  along the ladder, `m` switches scope model↔provider, `Enter` saves,
  `Esc` cancels. Custom `levels` in JSON change the ladder stops.
- Display: reasoning blocks render collapsed in the transcript
  (`appearance.show_reasoning=false` hides them entirely; `Ctrl+O` expands).
- API: `GET|POST /v1/reasoning`.

---

## 9. Context windows & compaction (`/compact`, auto at 85%)

`context.json` declares context-window sizes and the fill ratio that triggers
auto-compaction. **Model-specific settings are keyed by model ID alone —
provider is ignored for model entries** (the same model via two providers
shares one entry); a provider entry is only the fallback for models without
their own entry:

```json
{
  "default_context": 128000,
  "trigger_ratio": 0.85,
  "providers": { "openai": 128000, "NVIDIA NIM": 131072 },
  "models": {
    "gpt-4o-mini": { "context": 128000, "trigger": 0.9 },
    "nvidia/nemotron-3.5-super-vl-120b-a12b": { "context": 131072 }
  }
}
```

Resolution: model entry > provider entry > `default_context` > built-in
**65000** (`config.DefaultContextTokens`). When a provider is added in the
TUI (`/provider` → `+ Add new`), saki asks for its context window right after
the API key: accepts explicit numbers (`128000`), suffixed values (`64K`,
`128K`, `1M`, `1.5M`, optional `tokens` suffix/commas —
`config.ParseContextSize`, K/M/G decimal), `Enter` stores the **65K**
default, `Esc` skips (no provider entry); the answer persists to
`providers{}` here and echoes `context -> N tokens` in the transcript.
Re-asking/changing later: just edit `context.json` (model entries still win).
trigger likewise (model `trigger` > global `trigger_ratio` > **0.85**),
clamped to (0, 1]. Token usage is estimated without a tokenizer
(~4 chars/token over content/reasoning/tool args, +4/msg, +1000/image) —
treat percentages as approximate.

**Triggering:**

- **Auto**: at the top of every agent turn, if estimated active-context
  tokens ≥ trigger × context, compaction runs before the LLM call.
- **Manual**: `/compact` in the TUI (async; shows “compacting”, then the
  block; when idle look at status it reports usage/no-op reason). Available
  in TUI only — passive `run` relies on auto-compaction.

**What compaction does:** the provider is called once with a dedicated
summarizer prompt (rules: preserve goal, standing rules/constraints,
important data & facts verbatim, succeeded vs failed/blockers, user
preferences, files/commands, pending steps) over the older messages
(previous summary merged in on re-compaction). The kept tail is the most
recent ~⅛ of the window (auto; tool call/result pairs are never split) or
~250 tokens (manual). The result is stored on the session
(`compaction{summary, from_index, model, auto, tokens_before,
context_tokens, created_at}` in `session.json`).

**Transcripts:** the **full un-compacted transcript remains in
`session.json`** (`messages` is never mutated); what the model actually
receives is the *active* transcript — system prompt + compaction block +
kept tail — also written to **`<session_dir>/active_transcript.md`** at
compaction time, and rendered in the TUI between dashed rules:

```
--------------------compaction---------------------------
## Goal
…
---------------------------------------------------------
```

On resume/replay the block is re-inserted at its original position, so the
visible history stays honest. A failed summarizer call is non-fatal: auto
path logs an `error` event and continues un-compacted; manual reports the
error. API: none dedicated — frontends can read compaction state from
`session.json` / `GET /v1/sessions` payloads and trigger turns as usual.

**Streaming & styling:** when the provider supports streaming
(OpenAI-compatible), the summarizer call streams (`compaction_delta` events)
and frontends render the block live; non-streaming providers
(Anthropic/Gemini clients) deliver the final block in one `compaction`
event. Rendering (TUI): full-width gradient rules with a **centered**
`compaction` title, summary body rendered as glamour **markdown** on
completion (raw while streaming), closing full-width rule
(`tui.compactionBlockString`). The dashed plain-text form
(`agent.CompactionBlockText`) is what goes into the model's context and
`active_transcript.md`.

## 10. Web search & fetch (`web` tool)

Single unified tool on the `web` target, available in **inspect** mode.
Params: `action` (`search`|`fetch`), `query`, `url`, optional `provider`
override, `max_results` (default 5). Selected by `web.json`
(`search_provider` / `fetch_provider`, editable under
`/settings` → Tools → **Web Search** section:

- *Web search provider* / *Web fetch provider* — inline selects.
- *Web search keys…* — the Configure Keys form: per keyed provider, an
  **API Key** field hinting its `{ENV_VAR}` placeholder (e.g.
  `{TINYFISH_API_KEY}` — literal keys also accepted; empty clears) and a
  **Base URL** field hinting the built-in default (empty = default). Menu rows
  never reveal a literal key (`set (N chars)`; placeholders shown verbatim).

Real provider endpoints (defaults in code):

| Provider | Action | Endpoint & auth | Notes |
|---|---|---|---|
| `tinyfish` | search | `GET https://api.search.tinyfish.ai/?query=…`, header `X-API-Key` | Returns 10/page; `max_results` truncates locally. A `base_url` override naming the search host derives the fetch host (`api.search.`→`api.fetch.`) |
| `tinyfish` | fetch | `POST https://api.fetch.tinyfish.ai {"urls":[url],"format":"markdown"}`, `X-API-Key` | Markdown extracted text, 32 KB cap; client timeout 150 s (browser rendering) |
| `tavily` | search | `POST https://api.tavily.com/search {"api_key","query","max_results"}` | Keyless → error (see below) |
| `brave` | search | `GET https://api.search.brave.com/res/v1/web/search?q=…&count=…`, header `X-Subscription-Token` | |
| `duckduckgo` | search | keyless HTML scrape of `html.duckduckgo.com` | Default when nothing configured |
| `direct` | fetch | plain GET + strip script/style/tags, 32 KB cap | Default fetch |

Semantics that matter when debugging:

- **Attribution header:** every non-error result starts with
  `[web search via <provider>]` / `[web fetch via <provider>]` — trust this
  header over the model's own claim about which provider answered.
- **No silent fallback:** a configured keyed provider with a missing key, an
  unexpanded `{…}` placeholder, or an HTTP ≥400 returns an explicit
  `error: <provider> … (<status> <CODE>): <message>` — it does **not** quietly
  retry DuckDuckGo. (The historical `api.tinyfish.io` host in old builds DNS-fails;
  the correct host is `api.search.tinyfish.ai`.)
- Keys/base URLs in `web.json` accept `{ENV_VAR}` placeholders exactly like
  provider keys (§3.1).

---

## 11. Sessions, scratch, tasks on disk

```
~/.saki/sessions/<YYYY-MM-DD>/chat-<HHMMSS>-<session-name>/
├── session.json      # full conversation (messages, mode/goal, ids, provider/model)
├── state.json        # {provider, model, target, updated_at} for that session
├── scratch/          # $SCRATCH for run_command in this session
└── tasks/<task-id>.log   # full PTY output per background task
```

- Session directory is created by `SessionStore` for the launch target;
  `run_command` gets `SCRATCH=<…>/scratch` and task logs go to `…/tasks/`.
- Resume: `/sessions` (current directory only — sessions are keyed by target
  dir), `saki -c` (newest for this dir), `saki -c <id|prefix>`.
- Resuming replays the full transcript (tool results included) in the TUI.
- Server: `GET /v1/sessions` lists active + persisted sessions; `POST /v1/chat`
  accepts an existing `session_id` to continue it.

---

## 12. Skills & AGENTS.md (instruction loading)

Discovered at startup for a target directory (disable with
`agent.load_skills=false`):

- `~/.agents/AGENTS.md`, then `<target>/AGENTS.md` — full text injected into
  the system prompt (workspace last, so it wins on conflict).
- `~/.agents/skills/*/SKILL.md` (global), then
  `<target>/.agents/skills/*/SKILL.md` (workspace **overrides global by skill
  name**). Directory name is the fallback name; frontmatter wins:

  ```markdown
  ---
  name: my-skill
  description: One line the model sees in the index
  ---
  # Body the model reads on demand…
  ```

- Only an **index** (name, scope, description, absolute path) is appended to
  the system prompt; the model is instructed to `read_file` a skill's
  `SKILL.md` when relevant. This very file (`saki` skill) is a global skill
  auto-installed there by `build.sh --install` (§14) — when operating saki,
  this reference is available to the running agent by design.

---

## 13. Headless server & custom frontends (HTTP/SSE API)

` saki serve [--daemon] --port 17890 --target .` exposes (CORS `*`, methods
`GET, POST, DELETE, OPTIONS`):

| Route | Purpose |
|---|---|
| `GET /health` | Health check |
| `GET /v1/targets` | Attached targets + tool counts |
| `GET /v1/sessions` | Active + persisted sessions |
| `POST /v1/chat` | Run a turn: `{"session_id","message","stream":true}` → SSE events (`assistant`, `tool_call`, `tool_result`, `mode`, `task_done`, `done`, …) when streaming |
| `GET /v1/providers` | Provider list (built-in + custom from `providers.json`) |
| `DELETE /v1/providers/{name}` | Remove a custom provider (404 if absent) |
| `GET /v1/models`, `POST /v1/models` | List enabled models / switch active model |
| `GET /v1/settings`, `POST /v1/settings` | Module settings map (same store as the TUI) |
| `GET /v1/web`, `POST /v1/web` | Web providers config (`web.json`) |
| `GET /v1/reasoning`, `POST /v1/reasoning` | Think-mode rules (`reasoning.json`) |
| `GET /v1/capabilities`, `POST /v1/capabilities` | Vision overrides (`capabilities.json`) |
| `GET /v1/tools`, `POST /v1/tools` | Tools with enabled state; POST `{"disabled":{"<tool>":true}}` (`tools.json`, live) |
| `GET /v1/sysprompt`, `POST /v1/sysprompt` | Structured prompt (`sysprompt.json`); GET fills `base` with the built-in when unset |
| `GET /v1/tasks`, `GET /v1/tasks/{id}`, `POST /v1/tasks/{id}/input`, `POST /v1/tasks/{id}/kill` | Background PTY task inspection/control |

Frontend guidance: build external UIs (web/desktop) against `/v1/chat` SSE +
the config endpoints above; every settings key the TUI exposes is readable/
writable here, so a web frontend can implement provider/model/reasoning/vision/
web/settings screens without touching files directly. Mode transitions arrive
as `mode` events — mirror the inspect→edit gating in any custom UI.

---

## 14. Building & installing (incl. this skill)

```bash
./build.sh                     # host build -> ./saki (static, CGO_ENABLED=0, stripped)
./build.sh --test --install    # tests, build, install binary + this skill
./build.sh --all               # linux/amd64, arm64, arm(v7), riscv64, android/arm64 -> ./dist/
./build.sh --os linux --arch arm64 --out ./dist/saki-arm64
```

- Env overrides: `TARGETOS TARGETARCH GOARM OUTPUT INSTALL=1 BUILD_ALL=1
  RUN_TESTS=1 PKG LDFLAGS EXTRA_FLAGS`. 32-bit `arm` builds use `CGO_ENABLED=1`
  and `-buildvcs=false` (also Termux/android) — matches upstream's armhf fix.
- Install destinations: Termux `$PREFIX/bin/saki`; Linux `/usr/local/bin/saki`
  when writable, else `~/.local/bin/saki`.
- **Skill auto-install:** `--install` also installs this skill to
  `~/.agents/skills/saki/SKILL.md` — but only when the installed copy is
  **missing or differs** from the repo copy (`cmp`); an up-to-date skill is left
  untouched, a stale/edited/missing one is (re)written. Re-running
  `./build.sh --install` after pulling changes is how the skill stays current.
  (Container/manual deploys: copy binary + `skills/saki/SKILL.md` likewise.)

---

## 15. Troubleshooting playbook (check in this order)

1. **Wrong provider/model answered** — check the `[web … via …]` header (web)
   and `state.json` + env/flags precedence (§1): a stale `state.json` wins
   over defaults but never over `SAKI_PROVIDER`/`--provider`.
2. **“placeholder … was not expanded”** — the env var isn't set in the shell/
   service environment saki was launched from (not the editor terminal).
   Export it there, or paste a literal key in the Configure Keys form.
3. **TinyFish DNS/timeout errors** — old builds pointed at `api.tinyfish.io`;
   current builds use `api.search.tinyfish.ai` / `api.fetch.tinyfish.ai` with
   `X-API-Key`. Check for a stale `base_url` override in `web.json`/settings.
4. **Model can't see/edit files** — confirm mode: writes need edit mode
   (`enter_edit_mode`); `read_file` is target-root-scoped (no `../` escapes,
   no reading `~/.config/saki` from inside a target elsewhere). Writes
   *outside* the root are allowed only via the HIL gate (§2.2): check
   `workspace_rules.json` rules first, then whether a human denied the prompt
   (answer is in the transcript) — in `serve` mode outside writes always deny.
5. **Images come back as “non-text file”** — model isn't multimodal: enable via
   `/vision` (writes `capabilities.json`) or fix the name heuristics (§7).
6. **Reasoning effort not applying** — model rule beats provider rule, and a
   disabled rule means default effort; check `reasoning.json` scope + the
   `GET /v1/reasoning` resolved view. `sysprompt.json`/`load_skills` changes
   need a restart; web/tools changes are live.
7. **Tool missing entirely** — check `tools.json` disables and `/tools`
   (mode gating hides write/HTTP/MCP tools in inspect — that's by design).
8. **TUI rendering garbled after resize/paste** — `Ctrl+L` recomposes;
   paste via bracketed paste (don't type multi-line prompts char-by-char
   through tmux `send-keys` without paste mode), and check
   `appearance.live_tty_lines`/`tools.max_diff_lines` if blocks wrap oddly.
