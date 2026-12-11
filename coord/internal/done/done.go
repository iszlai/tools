// Package done closes a finished task: optional vault capture by the worker, kill the tmux session,
// remove the worktree (keeping the branch), mark the th issue done, and close it out in coord.db.
package done

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/prompts"
	"github.com/iszlai/tools/coord/internal/store"
	"github.com/iszlai/tools/coord/internal/tasks"
	"github.com/iszlai/tools/coord/internal/th"
)

// Capture tuning. Variables so tests can shorten them.
var (
	// CaptureTimeout is how long Done waits for the worker's Stop hook after sending the done prompt.
	CaptureTimeout = 5 * time.Minute
	// PollInterval is how often the store is polled while waiting.
	PollInterval = time.Second
)

// Data is what done.md.tmpl is rendered with.
type Data = prompts.DoneData

// Service runs the Done flow.
type Service struct {
	tasks *tasks.Service
}

func New(svc *tasks.Service) *Service { return &Service{tasks: svc} }

// DirtyError means the worktree has uncommitted or untracked changes, so it was not removed.
type DirtyError struct {
	Worktree string
	Status   string
}

func (e *DirtyError) Error() string {
	return fmt.Sprintf("worktree %s has uncommitted changes, so it was not removed; commit, stash or discard them and press Done again:\n%s", e.Worktree, e.Status)
}

// Done closes task id. Steps are ordered so a failure leaves the task recoverable and Done can be re-run:
// capture (once) -> refuse if the worktree is dirty (session left running) -> kill session -> remove worktree
// -> th done -> stage done, inbox resolved, event.
func (s *Service) Done(ctx context.Context, id string, capture bool) error {
	task, err := s.tasks.Get(ctx, id)
	if err != nil {
		return err
	}
	db := s.tasks.Store()
	row, err := db.Get(ctx, id)
	if err != nil {
		return err
	}
	cfg := s.tasks.Config()

	captured, timedOut := false, false
	if capture && task.SessionLive && !s.hasEvent(ctx, id, "done-captured") {
		timedOut, err = s.capture(ctx, row, task.Title)
		if err != nil {
			return fmt.Errorf("done %s: capture: %w", id, err)
		}
		captured = true
		payload := ""
		if timedOut {
			payload = "worker did not go idle before the timeout; continuing"
		}
		if err := db.AddEvent(ctx, id, "done-captured", payload); err != nil {
			return err
		}
	}

	wtExists := dirExists(row.Worktree)
	if wtExists {
		status, err := git(ctx, row.Worktree, "status", "--porcelain")
		if err != nil {
			return fmt.Errorf("done %s: %w", id, err)
		}
		if status != "" {
			return &DirtyError{Worktree: row.Worktree, Status: status}
		}
	}

	if _, err := run(ctx, "", cfg.TmuxBin, cfg.TmuxArgs("kill-session", "-t", "="+row.TmuxSession)...); err != nil && tmuxSessionExists(ctx, cfg.TmuxBin, cfg.TmuxArgs("has-session", "-t", "="+row.TmuxSession)) {
		return fmt.Errorf("done %s: kill session: %w", id, err)
	}

	if wtExists {
		if _, err := git(ctx, row.RepoPath, "worktree", "remove", row.Worktree); err != nil {
			return fmt.Errorf("done %s: remove worktree (branch %s kept): %w", id, row.Branch, err)
		}
	} else {
		_, _ = git(ctx, row.RepoPath, "worktree", "prune") // drop a stale registration of a vanished dir
	}

	board := th.Client{Bin: cfg.ThBin, Board: filepath.Join(cfg.DataDir, ".taskhound.yaml")}
	if task.Status != "done" {
		if err := board.SetStatus(ctx, id, "done"); err != nil {
			return fmt.Errorf("done %s: %w", id, err)
		}
		_ = board.Comment(ctx, id, fmt.Sprintf("coord: done; worktree removed, branch %s kept", row.Branch))
	}

	if err := db.Update(ctx, id, map[string]any{"stage": "done"}); err != nil {
		return err
	}
	if _, err := db.DB().ExecContext(ctx, `UPDATE inbox SET resolved_at=? WHERE task_id=? AND resolved_at=''`,
		time.Now().UTC().Format(time.RFC3339), id); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"captured": captured, "capture_timed_out": timedOut, "branch": row.Branch})
	return db.AddEvent(ctx, id, "done", string(payload))
}

// capture sends the done prompt and waits for the Stop hook (idle with a newer state_at).
func (s *Service) capture(ctx context.Context, row store.Row, title string) (timedOut bool, err error) {
	cfg := s.tasks.Config()
	text, err := Prompt(cfg.DataDir, Data{ID: row.ID, Title: title, HandoffPath: s.tasks.HandoffPath(row.ID), VaultDir: cfg.VaultDir})
	if err != nil {
		return false, err
	}
	if err := s.tasks.SendToSession(ctx, row.TmuxSession, text); err != nil {
		return false, err
	}
	deadline := time.NewTimer(CaptureTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(PollInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-deadline.C:
			return true, nil
		case <-tick.C:
			cur, err := s.tasks.Store().Get(ctx, row.ID)
			if err != nil {
				return false, err
			}
			if cur.State == "idle" && newerThan(cur.StateAt, row.StateAt) {
				return false, nil
			}
		}
	}
}

// Prompt renders done.md.tmpl as one line (it is typed into the session, where a newline would submit early).
func Prompt(dataDir string, d Data) (string, error) {
	out, err := prompts.Render(dataDir, "done.md.tmpl", d)
	if err != nil {
		return "", err
	}
	return strings.Join(strings.Fields(out), " "), nil
}

func (s *Service) hasEvent(ctx context.Context, id, kind string) bool {
	var n int
	_ = s.tasks.Store().DB().QueryRowContext(ctx, `SELECT count(*) FROM events WHERE task_id=? AND kind=?`, id, kind).Scan(&n)
	return n > 0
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

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return p != "" && err == nil && st.IsDir()
}

func tmuxSessionExists(ctx context.Context, bin string, args []string) bool {
	_, err := run(ctx, "", bin, args...)
	return err == nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	return run(ctx, dir, "git", args...)
}

func run(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimRight(out.String(), "\n"), nil
}
