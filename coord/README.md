# OrbitDeck (coord)

OrbitDeck is a macOS desktop app for running many Claude Code work threads at once. Each task gets its own git
worktree and tmux session running `claude`, tracked on a taskhound board (`th`). coord shows what's
in progress, what is waiting on you, and lets you jump into any task's terminal.

Built with Wails (Go + React/TypeScript, xterm.js).

## What it does

- **Tasks**: "New task" → th issue + `git worktree` + tmux session `coord-<TH-n>` with claude and a
  boot prompt (worker contract + related notes). Clicking a task attaches its terminal.
- **Waiting on me**: hooks (scoped to coord sessions via `claude --settings`) turn questions, PR
  reviews, posts to make, approvals and deploys into inbox items, with macOS notifications. Workers
  end a turn with `coord ask <answer|review|deploy|verify|fyi> "<one sentence>"`; otherwise the turn
  shows as an "update" with the reply's first sentence.
- **Handoff + respawn**: every worker keeps `handoff.md` current; Respawn restarts claude with a fresh
  context from the handoff plus git/PR/board state.
- **PR tracking**: polls `gh` for checks, reviews and unresolved threads; nudges an idle worker to
  address comments or resolve merge conflicts. PRs mentioned in the conversation (URL or "PR #N")
  are tracked too, so a fix merged from another branch still leads to the deploy step.
- **Slack drafts**: review and deploy posts are drafted from editable templates with a Copy button.
  coord never sends anything to Slack.
- **Fork + task messages**: `coord fork`, `coord show <id>`, `coord msg <id> "…"` (delivered when the
  target is idle, rate limited).
- **Merge → deploy → verify**: buttons; the deploy command is typed into a tmux window, not run.
- **Orchestrator**: a pinned claude session for the whole board, fed by `coord brief`.
- **Auth banner**: checks gcloud tokens and a dated MCP reauth marker; workers run `coord auth-check`.
- **Done**: optional capture prompt, refuses a dirty worktree, removes the worktree, marks th done.
- **Prompts view**: every prompt, template and subagent definition is viewable and editable.
- **Terminal drawer**: Ctrl+` opens a plain shell (`coord-shell`).

## Requirements

`claude`, `tmux`, `git`, `gh`, `th` on PATH. Go 1.26 and the Wails CLI to build.

## Build

```sh
wails build            # → build/bin/OrbitDeck.app (binary and worker CLI: coord)
make help              # dev, build, install (to ~/Applications), test, check, ...
go test ./...          # godog end-to-end scenarios (private tmux socket, fake claude)
```

## Configuration

Data lives in `$COORD_DATA` (default `~/repos/coord-ai`): the th board, `coord.db`, per-task files,
prompt overrides and worktrees. Settings are read from the environment, then from
`$COORD_DATA/coord.env` (`KEY=VALUE` lines), so the desktop app can be configured without shell
variables.

| Key | Default | Meaning |
|---|---|---|
| `COORD_DEPLOY_CMD` | (none) | Typed after updating the default branch; `{linear}` is replaced by the task's Linear id |
| `COORD_REVIEW_CHANNEL` | `#pr-reviews` | Channel shown on review-request drafts |
| `COORD_DEPLOY_CHANNEL` | `#deploys` | Channel shown on deploy drafts |
| `COORD_VAULT` | (none) | Markdown notes folder searched for related notes at task start |
| `COORD_MCP_REAUTH` | (none) | Command that re-authorises MCP servers; enables the MCP check |
| `COORD_MERGE_METHOD` | `squash` | `gh pr merge` method |
| `COORD_TH`, `COORD_TMUX`, `COORD_GH`, `COORD_GCLOUD`, `COORD_CLAUDE` | binary names | Override tool paths |

Example `coord.env`:

```sh
COORD_DEPLOY_CMD=./deploy.sh {linear}
COORD_REVIEW_CHANNEL=#code-review
COORD_VAULT=~/notes
```
