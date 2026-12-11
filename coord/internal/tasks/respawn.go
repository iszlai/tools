package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/prompts"
	"github.com/iszlai/tools/coord/internal/store"
)

// Graceful respawn tuning. Variables so tests can shorten them.
var (
	// RespawnGraceTimeout is how long a graceful respawn waits for the old session's Stop hook.
	RespawnGraceTimeout = 3 * time.Minute
	// RespawnPollInterval is how often the store is polled while waiting.
	RespawnPollInterval = time.Second
)

// HandoffPath is where a task's worker keeps its handoff notes.
func (s *Service) HandoffPath(id string) string {
	return filepath.Join(s.cfg.DataDir, "tasks", id, "handoff.md")
}

// Respawn restarts the task's claude with a fresh context in the same worktree and tmux session name.
// If graceful and the session is live, the old agent is first asked to update handoff.md and the call
// waits for its Stop hook (idle with a newer state_at), up to RespawnGraceTimeout.
func (s *Service) Respawn(ctx context.Context, id string, graceful bool) (model.Task, error) {
	s.respawning.Store(id, true)
	defer s.respawning.Delete(id)
	task, err := s.Get(ctx, id)
	if err != nil {
		return model.Task{}, err
	}
	row, err := s.db.Get(ctx, id)
	if err != nil {
		return model.Task{}, err
	}
	timedOut := false
	if graceful && task.SessionLive {
		timedOut, err = s.askForHandoff(ctx, row)
		if err != nil {
			return model.Task{}, fmt.Errorf("respawn %s: %w", id, err)
		}
		if timedOut {
			_ = s.db.AddEvent(ctx, id, "respawn-timeout", "old session did not update handoff before the timeout; respawning anyway")
		}
	}

	_, _ = s.tmux(ctx, "kill-session", "-t", "="+row.TmuxSession) // fine if it is already gone

	path, err := s.writeRespawnPrompt(ctx, task, row)
	if err != nil {
		return model.Task{}, fmt.Errorf("respawn %s: %w", id, err)
	}
	sessionID, err := s.Launch(ctx, LaunchSpec{TaskID: id, Session: row.TmuxSession, Worktree: row.Worktree, PromptPath: path})
	if err != nil {
		return model.Task{}, fmt.Errorf("respawn %s: %w", id, err)
	}
	if err := s.db.Update(ctx, id, map[string]any{"claude_session_id": sessionID, "state": ""}); err != nil {
		return model.Task{}, err
	}
	payload, _ := json.Marshal(map[string]any{"graceful": graceful, "timed_out": timedOut, "prompt": path})
	if err := s.db.AddEvent(ctx, id, "respawned", string(payload)); err != nil {
		return model.Task{}, err
	}
	s.respawning.Delete(id)
	return s.Get(ctx, id)
}

// askForHandoff types the update request into the live session and waits for the Stop hook.
func (s *Service) askForHandoff(ctx context.Context, row store.Row) (timedOut bool, err error) {
	msg := fmt.Sprintf("coord: you are about to be restarted with a fresh context. Update %s now so a new session can continue from it (goal, current state, decisions, next step, open questions), then stop.", s.HandoffPath(row.ID))
	if err := s.typeInto(ctx, row.TmuxSession, msg); err != nil {
		return false, err
	}
	deadline := time.NewTimer(RespawnGraceTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(RespawnPollInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-deadline.C:
			return true, nil
		case <-tick.C:
			cur, err := s.db.Get(ctx, row.ID)
			if err != nil {
				return false, err
			}
			if cur.State == "idle" && newerThan(cur.StateAt, row.StateAt) {
				return false, nil
			}
		}
	}
}

func newerThan(at, prev string) bool {
	if at == prev {
		return false
	}
	a, aerr := time.Parse(time.RFC3339, at)
	p, perr := time.Parse(time.RFC3339, prev)
	if aerr != nil || perr != nil {
		return at != ""
	}
	return a.After(p)
}

func (s *Service) writeRespawnPrompt(ctx context.Context, task model.Task, row store.Row) (string, error) {
	taskDir := filepath.Join(s.cfg.DataDir, "tasks", task.ID)
	if err := os.MkdirAll(taskDir, 0o755); err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "You are continuing task %s '%s' in a fresh session. Previous session's state follows.\n\n", task.ID, task.Title)

	handoff, err := os.ReadFile(s.HandoffPath(task.ID))
	if err != nil {
		handoff = []byte("(no handoff.md found)")
	}
	fmt.Fprintf(&b, "## Handoff (%s)\n\n%s\n\n", s.HandoffPath(task.ID), strings.TrimSpace(string(handoff)))

	contract, err := prompts.Boot(s.cfg.DataDir, prompts.BootData{
		ID: task.ID, Title: task.Title, Prompt: "(see the handoff above; the original prompt is in the th issue)",
		Repo: row.RepoPath, Branch: row.Branch, Worktree: row.Worktree, DataDir: s.cfg.DataDir, HandoffPath: s.HandoffPath(task.ID),
	})
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&b, "## Task brief and worker contract\n\n%s\n\n", strings.TrimSpace(contract))

	b.WriteString("## Repository state (gathered by coord)\n\n")
	status, _ := run(ctx, row.Worktree, "git", "status", "--short")
	fmt.Fprintf(&b, "git status --short:\n```\n%s\n```\n\n", status)
	base := defaultBase(ctx, row.RepoPath)
	logOut, lerr := run(ctx, row.Worktree, "git", "log", "--oneline", "-15", base+"..HEAD")
	heading := "git log --oneline -15 " + base + "..HEAD"
	if lerr != nil {
		logOut, _ = run(ctx, row.Worktree, "git", "log", "--oneline", "-15")
		heading = "git log --oneline -15"
	} else if logOut == "" {
		logOut = "(no commits beyond " + base + ")"
	}
	fmt.Fprintf(&b, "%s:\n```\n%s\n```\n\n", heading, logOut)

	if task.PRURL != "" || task.PRNumber != 0 {
		fmt.Fprintf(&b, "Pull request: %s (number %d)\n- state: %s\n- CI: %s\n- review: %s\n- unresolved review threads: %d\n\n",
			task.PRURL, task.PRNumber, orNone(task.PRState), orNone(task.CIState), orNone(task.ReviewState), task.Unresolved)
	}

	b.WriteString("## Decision log (th log issue)\n\n")
	b.WriteString(s.thLogIssue(ctx, task.ID) + "\n\n")
	b.WriteString("## Issue comments\n\n")
	b.WriteString(s.thComments(ctx, task.ID) + "\n\n")

	if p := transcriptPath(row.Worktree, row.ClaudeSessionID); p != "" {
		fmt.Fprintf(&b, "## Previous transcript\n\nThe previous session's full transcript (JSONL, read it only if the above is not enough): %s\n", p)
	}

	path := filepath.Join(taskDir, "respawn-"+time.Now().UTC().Format("20060102T150405.000000000Z")+".md")
	return path, os.WriteFile(path, []byte(b.String()), 0o644)
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func (s *Service) thLogIssue(ctx context.Context, id string) string {
	cmd := exec.CommandContext(ctx, s.cfg.ThBin, "log", "issue", "-f", filepath.Join(s.cfg.DataDir, ".taskhound.yaml"), "-full", id)
	cmd.Dir = s.cfg.DataDir
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || strings.TrimSpace(out.String()) == "" {
		return "(no entries)"
	}
	return strings.TrimSpace(out.String())
}

func (s *Service) thComments(ctx context.Context, id string) string {
	cmd := exec.CommandContext(ctx, s.cfg.ThBin, "show", "-json", "-f", filepath.Join(s.cfg.DataDir, ".taskhound.yaml"), id)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "(unavailable)"
	}
	var is struct {
		Comments []struct{ At, Author, Body string } `json:"comments"`
	}
	if err := json.Unmarshal(out.Bytes(), &is); err != nil || len(is.Comments) == 0 {
		return "(none)"
	}
	var b strings.Builder
	for _, c := range is.Comments {
		fmt.Fprintf(&b, "- %s %s: %s\n", c.At, c.Author, c.Body)
	}
	return strings.TrimSpace(b.String())
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// transcriptPath returns the previous session's Claude Code transcript if it exists on disk.
// Claude names the project dir after the cwd with every non-alphanumeric character (including '/' and '.') as '-'.
func transcriptPath(worktree, sessionID string) string {
	if sessionID == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dirs := []string{worktree}
	if r, err := filepath.EvalSymlinks(worktree); err == nil && r != worktree {
		dirs = append(dirs, r)
	}
	for _, d := range dirs {
		p := filepath.Join(home, ".claude", "projects", nonAlnum.ReplaceAllString(d, "-"), sessionID+".jsonl")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Recover brings back a task whose tmux session is gone (tmux server killed, machine restarted).
// It resumes the same claude conversation when its transcript still exists, so the worker keeps its
// context; otherwise it falls back to a hard Respawn from the handoff.
func (s *Service) Recover(ctx context.Context, id string) (model.Task, error) {
	task, err := s.Get(ctx, id)
	if err != nil {
		return model.Task{}, err
	}
	if task.SessionLive {
		return model.Task{}, fmt.Errorf("recover %s: session %s is already running", id, task.TmuxSession)
	}
	row, err := s.db.Get(ctx, id)
	if err != nil {
		return model.Task{}, err
	}
	if transcriptPath(row.Worktree, row.ClaudeSessionID) == "" {
		return s.Respawn(ctx, id, false)
	}
	s.respawning.Store(id, true)
	defer s.respawning.Delete(id)
	dir := filepath.Join(s.cfg.DataDir, "tasks", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return model.Task{}, err
	}
	path := filepath.Join(dir, "recover-"+time.Now().UTC().Format("20060102T150405.000000000Z")+".md")
	msg := "coord restarted this session after its terminal went away. Continue where you left off; if unsure, re-read handoff.md."
	if err := os.WriteFile(path, []byte(msg+"\n"), 0o644); err != nil {
		return model.Task{}, err
	}
	if _, err := s.Launch(ctx, LaunchSpec{TaskID: id, Session: row.TmuxSession, Worktree: row.Worktree, PromptPath: path, Resume: row.ClaudeSessionID}); err != nil {
		return model.Task{}, fmt.Errorf("recover %s: %w", id, err)
	}
	if err := s.db.Update(ctx, id, map[string]any{"state": ""}); err != nil {
		return model.Task{}, err
	}
	if err := s.db.AddEvent(ctx, id, "recovered", row.ClaudeSessionID); err != nil {
		return model.Task{}, err
	}
	s.respawning.Delete(id)
	return s.Get(ctx, id)
}

// typeInto types text into the session's active pane and presses Enter. Pane targets need the trailing
// colon for an exact session match ("=name:"); SendToSession's "=name" is rejected by tmux for send-keys.
func (s *Service) typeInto(ctx context.Context, session, text string) error {
	target := "=" + session + ":"
	if _, err := s.tmux(ctx, "send-keys", "-t", target, "-l", text); err != nil {
		return err
	}
	_, err := s.tmux(ctx, "send-keys", "-t", target, "Enter")
	return err
}
