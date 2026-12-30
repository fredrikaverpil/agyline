# agyline

A minimalistic and opinionated
[Antigravity CLI status line](https://antigravity.google/docs/cli/statusline).

<img width="1117" height="115" alt="agyline dark theme" src="https://github.com/user-attachments/assets/a3dd9130-abd4-4e0d-a5af-746b7162c93d" />
<img width="1117" height="115" alt="agyline light theme" src="https://github.com/user-attachments/assets/15069ae7-1235-4d5c-86b8-43f088244713" />

It displays the plan tier, active model, context window usage, and active model
group's 5-hour/weekly quota usage as ANSI-colored progress bars on line 1, and
the execution mode (plus optional conversation title and pull request) on line
2. Written in Go with no external dependencies (stdlib only).

## Indicator legend

| Indicator                                            | Meaning                                                                             |
| ---------------------------------------------------- | ----------------------------------------------------------------------------------- |
| `⚠️`                                                 | Approaching auto-compaction threshold (≥80% of auto-compaction ceiling)             |
| `🥵`                                                 | Extended context (>200k tokens) — model quality may degrade                         |
| `🥊`                                                 | Prompt cache miss / cold (latest request had no cached input tokens)                |
| `🔥▂` `🔥▄▂` `🔥▆▄▂`                                 | Google Service Health disruption (minor / major / critical, Enterprise & Workspace) |
| `↑`                                                  | New `agyline` update available                                                      |
| `⏸ manual` `▸▸ auto` `▸▸ accept-edits` `⏸ plan`      | Active execution mode (`Shift+Tab` to cycle)                                        |
| `PR #41`                                             | GitHub PR for current branch (green ready, yellow pending, red failing, magenta merged, dim draft/closed) |

## Installation

1. Download the latest binary from
   [GitHub releases](https://github.com/fredrikaverpil/agyline/releases), or
   install with `go install github.com/fredrikaverpil/agyline@latest`.
2. Configure `agy` by running `/statusline /path/to/agyline` inside Antigravity
   CLI, or add `statusLine` to `~/.gemini/antigravity-cli/settings.json`:

```json
{
  "statusLine": {
    "type": "command",
    "command": "/path/to/agyline"
  }
}
```

> [!TIP]
>
> If installing via `go install`, set the command to `~/go/bin/agyline` (or
> `agyline` if `~/go/bin` is on your `PATH`).

## Flags

| Flag                  | Default | Description                                                                   |
| --------------------- | ------- | ----------------------------------------------------------------------------- |
| `-debug`              | `false` | Write logs to `/tmp/agyline/debug.log` and stdin to `/tmp/agyline/stdin.json` |
| `-cwd`                | `false` | Show working directory name in the status line                                |
| `-cwd-max-len`        | `30`    | Max display length for working directory name                                 |
| `-git-branch`         | `false` | Show git branch in the status line                                            |
| `-git-branch-max-len` | `30`    | Max display length for git branch                                             |
| `-cost`               | `false` | Show estimated session cost in the status line                                |
| `-effort`             | `false` | Show model effort level, e.g. `Gemini Neon (high)`                            |
| `-title`              | `false` | Show conversation title on the second line                                    |
| `-title-max-len`      | `40`    | Max display length for conversation title                                     |
| `-pr`                 | `false` | Show GitHub pull request on the second line                                   |
| `-status-file`        |         | Read status data from file instead of API                                     |
| `-update-file`        |         | Read update data from file instead of API                                     |
| `-version`            | `false` | Print version and exit                                                        |

Example with working directory, git branch, and conversation title enabled:

```json
{
  "statusLine": {
    "type": "command",
    "command": "agyline -cwd -git-branch -title"
  }
}
```

## Architecture

Single-binary design with `main.go` orchestrating `internal/` packages.

**Data flow:** stdin JSON → parse input (plan, model, context, quota, mode,
title, cost) → fetch service status (plan-aware, cached), check update (cached),
and read optional git branch → render ANSI output → stdout

Key components:

- **Plan & model identity:** Shortens `plan_tier` by stripping a leading
  `"Google AI "` prefix (e.g. `"Google AI Pro"` renders as `Pro`). Strips the
  trailing `(<effort>)` suffix from `model.display_name` by default when
  `model.effort` is set, while keeping planner variants such as
  `Orchestrator (Neon)` intact. Pass `-effort` to show lowercase effort in
  parentheses.
- **Context bar:** 5-char width using `█`/`░` with four color zones inspired by
  [Dax Horthy's "dumb zone" theory](https://www.youtube.com/watch?v=rmvDxxNubIg&t=493s).
  The bar shows the share of the full `context_window_size`
  (`total_input_tokens / context_window_size`), so 20% on a 1M window lines up
  with the 200k `🥵` indicator:
  - **Smart** (green, 0–40%) — model performs at full capability
  - **Dumb** (yellow, 41–60%) — quality starts to degrade
  - **Danger** (orange, 61%+) — significant quality loss
  - **Near compaction** (red + `⚠️`) — at 80% of `agy`'s auto-compaction
    ceiling, which takes precedence over the other zones. Derived from `agy`'s
    `used_percentage`, so it starts at 39% (~410k tokens) for a 512k ceiling on
    a 1M window and automatically follows `AGY_CLI_AUTO_COMPACT_OVERRIDE`.
- **Extended context indicator:** A `🥵` appears on the context bar when
  `exceeds_200k_tokens` is `true`, signaling the session has entered extended
  context territory where model quality may degrade.
- **Prompt cache miss:** A `🥊` appears on the context bar when the latest
  request in `context_window.current_usage` has input tokens and
  `cache_read_input_tokens == 0`. With `-debug`, each cold request logs its
  token counts. Unlike `claudeline`, there is no TTL countdown because Gemini
  implicit caching uses a best-effort server-managed TTL and `agy` does not
  expose cache expiry or idle refresh intervals.
- **Quota bars:** Read directly from `stdin.quota` (no extra subprocess or auth
  needed). Converts `remaining_fraction` to used percentage
  (`(1 - remaining_fraction) * 100`) and renders 5-char `█`/`░` bars (blue <75%,
  magenta 75–89%, red ≥90%) with local reset times (`HH:MM` today, `Mon 15:04`
  otherwise) for the active model's group only (`gemini-*` → `gemini-5h` /
  `gemini-weekly`; third-party models → `3p-5h` / `3p-weekly`). Disabled or
  credit-only buckets are omitted.
- **Execution mode, conversation title & pull request (line 2):** Always renders
  the active `cycle_mode` on a dedicated second line so status height stays
  steady when cycling with `Shift+Tab` and line 1 stays uncluttered: `⏸ manual`
  (dim, default), `▸▸ auto` (yellow), `▸▸ accept-edits` (bright magenta), and
  `⏸ plan` (green). Opt-in `-title` appends the dimmed `conversation_title`
  after `│`, normalized to a single line and truncated to `-title-max-len`
  (default 40). Opt-in `-pr` queries the current git branch's GitHub pull
  request via `gh pr view` (cached per directory + branch in `/tmp/agyline/`
  with 1min OK, 30s not-found/fail, and 15min unavailable TTLs, plus an
  in-flight lock to avoid duplicate fetches) and appends `│ PR #N` to the right
  of the title with a dim `PR` label and a status-colored, underlined, OSC 8
  hyperlinked `#N` (green ready/approved, yellow pending checks or
  review/changes requested, red failing checks, magenta merged, dim draft or
  closed); skipped silently when `gh` is not installed or not authenticated.
- **Service status (plan-aware):** Skipped on consumer plans (`Free`,
  `Google AI Plus`/`Pro`/`Ultra`) because Google exposes no public consumer
  Antigravity/Gemini JSON status feed. Enterprise/Cloud/Vertex plans fetch
  `https://status.cloud.google.com/incidents.json` (filtering
  `Google Antigravity for enterprises`, `Vertex Gemini API`, and
  `Gemini Enterprise`); Workspace/Team/Business plans fetch
  `https://www.google.com/appsstatus/dashboard/incidents.json` (filtering
  `Gemini`). Cached in `/tmp/agyline/status.json` with 2min OK TTL, 30s fail
  TTL, and an in-flight lock to avoid duplicate fetches. Shows an OSC 8
  hyperlinked orange fire icon with severity bars during active incidents:
  `🔥▂` (minor), `🔥▄▂` (major), `🔥▆▄▂` (critical). Hidden when all tracked
  services are operational.
- **Update check:** Fetches
  `https://api.github.com/repos/fredrikaverpil/agyline/releases/latest` (GitHub
  API, no auth required). Cached in `/tmp/agyline/update.json` with 24h OK TTL,
  15min fail TTL, and an in-flight lock. Shows an OSC 8 hyperlinked green `↑`
  when a newer release is available. Hidden when already on the latest version
  or when the version cannot be determined (e.g. `(devel)`, `(unknown)`).
- **Session cost:** Displays `cost.total_usd` as `$X.XX` when `-cost` is enabled
  and spend is greater than zero.
- **Working directory & git branch:** Opt-in `-cwd` shows the last path segment
  from `cwd` in stdin JSON; opt-in `-git-branch` runs
  `git -C <dir> symbolic-ref --short HEAD` (supporting subdirectories,
  worktrees, and submodules). Both truncate with an ellipsis to their configured
  max length.
- **Debug mode:** Pass `-debug` to write warnings and errors to
  `/tmp/agyline/debug.log` and dump the latest stdin JSON payload to
  `/tmp/agyline/stdin.json`.

## Development

This project uses [mise](https://mise.jdx.dev) to run linting, formatting, and
tests.

```sh
# List tasks
mise tasks

# Run task
mise run <task>

# Run all checks
mise run
```

### Capturing and rendering

`agyline` can be tested fully offline using a two-step workflow:

1. **Capture** (requires a live `agy` session + network): Configure `agy` with
   `agyline -debug` and trigger at least one status line refresh so
   `/tmp/agyline/stdin.json` is written. Then run `mise run testdata:capture`.
   This sanitizes sensitive fields (`email`, `session_id`, `conversation_id`,
   `conversation_title`, `transcript_path`, `cwd`, `branch`, `agent`,
   `subagents`, `cost`), saves the payload under `internal/stdin/testdata/`, and
   refreshes `internal/status/testdata/` and `internal/update/testdata/`.
2. **Render** (100% offline): Run `mise run testdata:render` to build and render
   all captured stdin payloads against the saved status and release fixtures.
   Pass `--json internal/stdin/testdata/<file>.json` to render a single fixture.

### Schema tests

- **Stdin payload:** `internal/stdin/testdata/stdin_*.json` files are named
  `stdin_<plan>_<model>.json`. A comprehensive `payload` struct in
  `internal/stdin/stdin_test.go` maps every known field. `TestPayloadSchema`
  uses `DisallowUnknownFields` to detect when `agy` adds new fields, and
  `TestPayloadDiff` reports field differences across snapshots (`go test -v`).
- **Service status:** `internal/status/testdata/status.json` (Google Cloud) and
  `status_workspace.json` (Google Workspace) are checked by
  `TestStatusResponseSchema` with `DisallowUnknownFields`.

## References

- [claudeline](https://github.com/fredrikaverpil/claudeline) — sibling status
  line for Claude Code
- [Antigravity CLI status line](https://antigravity.google/docs/cli/statusline)
