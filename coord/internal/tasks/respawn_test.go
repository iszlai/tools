package tasks_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/tasks"
)

type rworld struct {
	t        *testing.T
	cfg      config.Config
	repo     string
	svc      *tasks.Service
	argFile  string // fake claude's last arg
	stdinLog string // everything typed into the fake claude
	sawBusy  bool   // Get reported Respawning while Respawn ran
	allArgs  string // fake claude's full argv, one per line
	task     model.Task
	after    model.Task
	oldSess  string // pane pid before respawn
	prompt   string
	respErr  error
}

func (w *rworld) sh(dir, name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *rworld) tmux(args ...string) (string, error) {
	out, err := exec.Command("tmux", w.cfg.TmuxArgs(args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (w *rworld) waitFor(what string, d time.Duration, ok func() bool) error {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if ok() {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for %s", what)
}

func (w *rworld) fileHas(path, sub string) bool {
	b, _ := os.ReadFile(path)
	return strings.Contains(string(b), sub)
}

func (w *rworld) setup(title string) error {
	root := w.t.TempDir()
	w.t.Setenv("HOME", filepath.Join(root, "home")) // transcripts are looked up under $HOME/.claude
	data := filepath.Join(root, "data dir")
	w.repo = filepath.Join(root, "my repo")
	if err := os.MkdirAll(w.repo, 0o755); err != nil {
		return err
	}
	w.sh(w.repo, "git", "init", "-q", "-b", "main")
	w.sh(w.repo, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")

	w.argFile = filepath.Join(root, "claude-arg.txt")
	w.stdinLog = filepath.Join(root, "claude-stdin.txt")
	w.allArgs = filepath.Join(root, "claude-args.txt")
	fake := filepath.Join(root, "fake claude.sh")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$@\" > %q\nfor a; do last=$a; done\nprintf '%%s' \"$last\" > %q\nexec cat >> %q\n", w.allArgs, w.argFile, w.stdinLog)
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		return err
	}
	sock := fmt.Sprintf("coordtest-%d-%d", os.Getpid(), time.Now().UnixNano())
	w.cfg = config.Config{
		DataDir: data, WorktreeRoot: filepath.Join(data, "worktrees"), DBPath: filepath.Join(data, "coord.db"),
		ThBin: "th", TmuxBin: "tmux", TmuxSocket: sock, ClaudeCmd: []string{fake},
	}
	w.t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	svc, err := tasks.New(w.cfg)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { svc.Close() })
	w.svc = svc
	w.task, err = svc.Create(context.Background(), model.NewTaskInput{Title: title, Prompt: "do the thing", RepoPath: w.repo})
	if err != nil {
		return err
	}
	return w.waitFor("fake claude boot", 10*time.Second, func() bool { return w.fileHas(w.argFile, "do the thing") })
}

func (w *rworld) handoffSays(text string) error {
	p := w.svc.HandoffPath(w.task.ID)
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(b, []byte("\n"+text+"\n")...), 0o644)
}

func (w *rworld) dirtyFile(name string) error {
	return os.WriteFile(filepath.Join(w.task.Worktree, name), []byte("x"), 0o644)
}

// previousTranscript fakes the file Claude Code would have written for the old session.
func (w *rworld) previousTranscript() error {
	home, _ := os.UserHomeDir()
	cwd := w.task.Worktree
	if r, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = r
	}
	dir := filepath.Join(home, ".claude", "projects", regexpNonAlnum(cwd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, w.task.ClaudeSessionID+".jsonl"), []byte("{}\n"), 0o644)
}

func regexpNonAlnum(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, s)
}

func (w *rworld) sessionID() string {
	out, _ := w.tmux("display-message", "-p", "-t", "="+w.task.TmuxSession+":", "#{pane_pid}")
	return out
}

func (w *rworld) respawn(graceful bool, simulateHook bool, timeout time.Duration) error {
	tasks.RespawnPollInterval = 50 * time.Millisecond
	tasks.RespawnGraceTimeout = timeout
	w.oldSess = w.sessionID()
	_ = os.Remove(w.argFile)
	done := make(chan struct{})
	defer close(done)
	if simulateHook {
		go func() { // stands in for the Claude Code Stop hook writing coord.db
			for {
				select {
				case <-done:
					return
				case <-time.After(50 * time.Millisecond):
				}
				if w.fileHas(w.stdinLog, "restarted with a fresh context") {
					_ = w.svc.Store().Update(context.Background(), w.task.ID, map[string]any{
						"state": "idle", "state_at": time.Now().Add(2 * time.Second).UTC().Format(time.RFC3339)})
					return
				}
			}
		}()
	}
	go func() { // watches the task the way the sidebar does
		for {
			select {
			case <-done:
				return
			case <-time.After(50 * time.Millisecond):
			}
			if t, err := w.svc.Get(context.Background(), w.task.ID); err == nil && t.Respawning {
				w.sawBusy = true
			}
		}
	}()
	w.after, w.respErr = w.svc.Respawn(context.Background(), w.task.ID, graceful)
	return w.respErr
}

func (w *rworld) replaced() error {
	if w.oldSess == "" || w.sessionID() == "" || w.sessionID() == w.oldSess {
		return fmt.Errorf("session id before %q after %q: not replaced by a live session", w.oldSess, w.sessionID())
	}
	if !w.after.SessionLive {
		return fmt.Errorf("task reports session not live")
	}
	return nil
}

func (w *rworld) sessionChanged() error {
	if w.after.ClaudeSessionID == "" || w.after.ClaudeSessionID == w.task.ClaudeSessionID {
		return fmt.Errorf("claude session id %q unchanged", w.after.ClaudeSessionID)
	}
	return nil
}

func (w *rworld) promptContains(tbl *godog.Table) error {
	files, _ := filepath.Glob(filepath.Join(w.cfg.DataDir, "tasks", w.task.ID, "respawn-*.md"))
	if len(files) != 1 {
		return fmt.Errorf("respawn files: %v", files)
	}
	if err := w.waitFor("new claude prompt", 10*time.Second, func() bool { return w.fileHas(w.argFile, "continuing task") }); err != nil {
		return err
	}
	body, _ := os.ReadFile(files[0])
	arg, _ := os.ReadFile(w.argFile)
	for _, row := range tbl.Rows {
		sub := row.Cells[0].Value
		if !strings.Contains(string(body), sub) {
			return fmt.Errorf("respawn file lacks %q:\n%s", sub, body)
		}
		if !strings.Contains(string(arg), sub) {
			return fmt.Errorf("new claude's last argument lacks %q", sub)
		}
	}
	return nil
}

func (w *rworld) event(kind, sub string) error {
	var payload string
	rows, err := w.svc.Store().DB().Query(`SELECT payload FROM events WHERE task_id=? AND kind=?`, w.task.ID, kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := rows.Scan(&payload); err != nil {
			return err
		}
		if strings.Contains(payload, sub) {
			return nil
		}
	}
	return fmt.Errorf("no %q event with payload containing %q (last %q)", kind, sub, payload)
}

func (w *rworld) askedForHandoff() error {
	return w.waitFor("handoff request typed into the old session", 5*time.Second, func() bool {
		return w.fileHas(w.stdinLog, "restarted with a fresh context") && w.fileHas(w.stdinLog, w.svc.HandoffPath(w.task.ID))
	})
}

func TestRespawnFeatures(t *testing.T) {
	oldTimeout, oldPoll := tasks.RespawnGraceTimeout, tasks.RespawnPollInterval
	t.Cleanup(func() { tasks.RespawnGraceTimeout, tasks.RespawnPollInterval = oldTimeout, oldPoll })
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &rworld{t: t}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*w = rworld{t: t}
				return ctx, nil
			})
			sc.Step(`^a fresh coord data dir and a git repo with a running task "([^"]*)"$`, w.setup)
			sc.Step(`^the handoff says "([^"]*)"$`, w.handoffSays)
			sc.Step(`^the worktree has an uncommitted file "([^"]*)"$`, w.dirtyFile)
			sc.Step(`^a previous transcript exists for the task$`, w.previousTranscript)
			sc.Step(`^I respawn the task hard$`, func() error { return w.respawn(false, false, time.Minute) })
			sc.Step(`^I respawn the task gracefully while the Stop hook fires$`, func() error { return w.respawn(true, true, 20*time.Second) })
			sc.Step(`^the task showed as respawning while it ran and not after$`, func() error {
				if !w.sawBusy || w.after.Respawning {
					return fmt.Errorf("respawning during=%v after=%v, want true then false", w.sawBusy, w.after.Respawning)
				}
				return nil
			})
			sc.Step(`^I respawn the task gracefully with no Stop hook and a 1s timeout$`, func() error { return w.respawn(true, false, time.Second) })
			sc.Step(`^the tmux session was replaced by a new live one$`, w.replaced)
			sc.Step(`^the task's tmux session was killed$`, func() error {
				_, err := w.tmux("kill-session", "-t", "="+w.task.TmuxSession)
				return err
			})
			sc.Step(`^the previous transcript is gone$`, func() error {
				home, _ := os.UserHomeDir()
				matches, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", w.task.ClaudeSessionID+".jsonl"))
				for _, m := range matches {
					if err := os.Remove(m); err != nil {
						return err
					}
				}
				return nil
			})
			sc.Step(`^I recover the task$`, func() error {
				w.after, w.respErr = w.svc.Recover(context.Background(), w.task.ID)
				return w.respErr
			})
			sc.Step(`^the task's session is live again$`, func() error {
				if !w.after.SessionLive {
					return fmt.Errorf("session not live after recover")
				}
				return nil
			})
			sc.Step(`^the claude session id is unchanged$`, func() error {
				if w.after.ClaudeSessionID != w.task.ClaudeSessionID {
					return fmt.Errorf("session id %q, want %q", w.after.ClaudeSessionID, w.task.ClaudeSessionID)
				}
				return nil
			})
			sc.Step(`^claude was started with "--resume" and the old session id$`, func() error {
				want := "--resume\n" + w.task.ClaudeSessionID + "\n"
				return w.waitFor("claude args with "+want, 10*time.Second, func() bool { return w.fileHas(w.allArgs, want) })
			})
			sc.Step(`^the claude session id changed$`, w.sessionChanged)
			sc.Step(`^the respawn file and the new claude's prompt contain:$`, w.promptContains)
			sc.Step(`^a "([^"]*)" event exists with payload containing '(.*)'$`, w.event)
			sc.Step(`^the old session was asked to update the handoff$`, w.askedForHandoff)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"features/respawn.feature"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
