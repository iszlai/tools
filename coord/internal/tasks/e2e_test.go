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
	"github.com/iszlai/tools/coord/internal/th"
)

type world struct {
	t      *testing.T
	root   string
	cfg    config.Config
	repo   string
	svc    *tasks.Service
	bootTo string // fake claude's recorded last arg (the boot prompt)
	got    []model.Task
	last   model.Task
	err    error
}

func (w *world) sh(dir string, name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *world) setup() error {
	w.root = w.t.TempDir()
	data := filepath.Join(w.root, "data dir") // space on purpose
	w.repo = filepath.Join(w.root, "my repo")
	if err := os.MkdirAll(w.repo, 0o755); err != nil {
		return err
	}
	w.sh(w.repo, "git", "init", "-q", "-b", "main")
	w.sh(w.repo, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")

	w.bootTo = filepath.Join(w.root, "claude-arg.txt")
	fake := filepath.Join(w.root, "fake claude.sh")
	script := fmt.Sprintf("#!/bin/sh\nfor a; do last=$a; done\nprintf '%%s' \"$last\" > %q\nexec sleep 300\n", w.bootTo)
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		return err
	}
	sock := fmt.Sprintf("coordtest-%d-%d", os.Getpid(), time.Now().UnixNano())
	w.cfg = config.Config{
		DataDir: data, WorktreeRoot: filepath.Join(data, "worktrees"), DBPath: filepath.Join(data, "coord.db"),
		ThBin: "th", TmuxBin: "tmux", TmuxSocket: sock, ClaudeCmd: []string{fake},
	}
	w.t.Cleanup(func() { // only ever our private server
		_ = exec.Command("tmux", "-L", sock, "kill-server").Run()
	})
	svc, err := tasks.New(w.cfg)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { svc.Close() })
	w.svc = svc
	return nil
}

func (w *world) tmux(args ...string) (string, error) {
	out, err := exec.Command("tmux", w.cfg.TmuxArgs(args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (w *world) thClient() th.Client {
	return th.Client{Bin: w.cfg.ThBin, Board: filepath.Join(w.cfg.DataDir, ".taskhound.yaml")}
}

func (w *world) create(title, prompt string) error {
	w.last, w.err = w.svc.Create(context.Background(), model.NewTaskInput{Title: title, Prompt: prompt, RepoPath: w.repo})
	return nil
}

func (w *world) createOK(title, prompt string) error {
	if err := w.create(title, prompt); err != nil {
		return err
	}
	return w.err
}

func (w *world) createNonGit(title, prompt string) error {
	dir := filepath.Join(w.root, "plain")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	w.last, w.err = w.svc.Create(context.Background(), model.NewTaskInput{Title: title, Prompt: prompt, RepoPath: dir})
	return nil
}

func (w *world) issueExists(status, label string) error {
	is, err := w.thClient().List(context.Background(), label)
	if err != nil {
		return err
	}
	for _, i := range is {
		if i.ID == "TH-1" && i.Status == status {
			return nil
		}
	}
	return fmt.Errorf("no TH-1 with status %s label %s in %+v", status, label, is)
}

func (w *world) worktreeOnBranch(branch string) error {
	if w.last.Branch != branch {
		return fmt.Errorf("task branch %q, want %q", w.last.Branch, branch)
	}
	if got := w.sh(w.last.Worktree, "git", "branch", "--show-current"); got != branch {
		return fmt.Errorf("worktree on %q, want %q", got, branch)
	}
	wantDir := filepath.Join(w.cfg.WorktreeRoot, "my repo", "TH-1-fix-the-flaky-login-test")
	if w.last.Worktree != wantDir {
		return fmt.Errorf("worktree %q, want %q", w.last.Worktree, wantDir)
	}
	return nil
}

func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func (w *world) sessionRuns(session, task string) error {
	cwd, err := w.tmux("display-message", "-p", "-t", "="+session+":", "#{pane_current_path}")
	if err != nil {
		return fmt.Errorf("session %s: %v: %s", session, err, cwd)
	}
	if resolve(cwd) != resolve(w.last.Worktree) {
		return fmt.Errorf("session cwd %q, want %q", cwd, w.last.Worktree)
	}
	env, err := w.tmux("show-environment", "-t", "="+session, "COORD_TASK")
	if err != nil || env != "COORD_TASK="+task {
		return fmt.Errorf("session env %q (%v), want COORD_TASK=%s", env, err, task)
	}
	return nil
}

func (w *world) bootFiles() error {
	for _, f := range []string{"boot.md", "handoff.md"} {
		if _, err := os.Stat(filepath.Join(w.cfg.DataDir, "tasks", w.last.ID, f)); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) claudeGot(sub string) error {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(w.bootTo)
		if strings.Contains(string(b), sub) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	b, _ := os.ReadFile(w.bootTo)
	return fmt.Errorf("fake claude arg %q lacks %q", b, sub)
}

func (w *world) list() error {
	w.got, w.err = w.svc.List(context.Background())
	return w.err
}

func (w *world) listHas(n int, id string, live bool) error {
	if len(w.got) != n {
		return fmt.Errorf("got %d tasks, want %d: %+v", len(w.got), n, w.got)
	}
	if w.got[0].ID != id || w.got[0].SessionLive != live {
		return fmt.Errorf("got %+v, want %s live=%v", w.got[0], id, live)
	}
	if live && (w.got[0].Title == "" || w.got[0].Status != "doing" || w.got[0].Stage != "working") {
		return fmt.Errorf("incomplete merge: %+v", w.got[0])
	}
	return nil
}

func (w *world) killSession(s string) error {
	_, err := w.tmux("kill-session", "-t", "="+s)
	return err
}

func (w *world) failsWith(sub string) error {
	if w.err == nil || !strings.Contains(w.err.Error(), sub) {
		return fmt.Errorf("error %v, want containing %q", w.err, sub)
	}
	return nil
}

func (w *world) noIssueIn(status string) error {
	is, err := w.thClient().List(context.Background(), "")
	if err != nil {
		return err
	}
	for _, i := range is {
		if i.Status == status {
			return fmt.Errorf("issue %s is %s", i.ID, i.Status)
		}
	}
	return nil
}

func (w *world) noWorktrees() error {
	ents, _ := os.ReadDir(w.cfg.WorktreeRoot)
	if len(ents) != 0 {
		return fmt.Errorf("worktree root not empty: %v", ents)
	}
	if out := w.sh(w.repo, "git", "worktree", "list"); strings.Count(out, "\n") != 0 {
		return fmt.Errorf("extra worktrees:\n%s", out)
	}
	return nil
}

func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &world{t: t}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*w = world{t: t}
				return ctx, nil
			})
			sc.Step(`^a fresh coord data dir and a git repo with an initial commit$`, w.setup)
			sc.Step(`^I create a task titled "([^"]*)" with prompt "([^"]*)"$`, w.createOK)
			sc.Step(`^I create a task titled "([^"]*)" with prompt "([^"]*)" in a non-git directory$`, w.createNonGit)
			sc.Step(`^a th issue exists with status "([^"]*)" and label "([^"]*)"$`, w.issueExists)
			sc.Step(`^a worktree exists on branch "([^"]*)"$`, w.worktreeOnBranch)
			sc.Step(`^a live tmux session "([^"]*)" runs in the worktree with COORD_TASK "([^"]*)"$`, w.sessionRuns)
			sc.Step(`^boot.md and handoff.md exist for the task$`, w.bootFiles)
			sc.Step(`^the fake claude received a boot prompt containing "([^"]*)"$`, w.claudeGot)
			sc.Step(`^I list tasks$`, w.list)
			sc.Step(`^the list has (\d+) task "([^"]*)" with SessionLive (true|false)$`, func(n int, id, live string) error {
				return w.listHas(n, id, live == "true")
			})
			sc.Step(`^the tmux session "([^"]*)" is killed$`, w.killSession)
			sc.Step(`^creation fails with an error mentioning "([^"]*)"$`, w.failsWith)
			sc.Step(`^no th issue is in status "([^"]*)"$`, w.noIssueIn)
			sc.Step(`^no worktree directory exists$`, w.noWorktrees)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"../../features/tasks.feature"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
