package done_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/done"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/tasks"
	"github.com/iszlai/tools/coord/internal/th"
)

type world struct {
	t         *testing.T
	root      string
	repo      string
	vault     string
	argFile   string
	stdinLog  string
	cfg       config.Config
	svc       *tasks.Service
	th        th.Client
	doneErr   error
	hookFired atomic.Bool
}

func (w *world) sh(dir, name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *world) waitFor(what string, d time.Duration, ok func() bool) error {
	for deadline := time.Now().Add(d); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return nil
		}
	}
	return fmt.Errorf("timed out waiting for %s", what)
}

func (w *world) read(p string) string { b, _ := os.ReadFile(p); return string(b) }

// setup isolates everything: temp data dir, temp vault, private tmux socket, fake claude, via coord's env vars.
func (w *world) setup() error {
	w.root = w.t.TempDir()
	w.repo = filepath.Join(w.root, "my repo")
	w.vault = filepath.Join(w.root, "vault")
	for _, d := range []string{w.repo, filepath.Join(w.vault, "wiki")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	w.sh(w.repo, "git", "init", "-q", "-b", "main")
	w.sh(w.repo, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")

	w.argFile = filepath.Join(w.root, "claude-arg.txt")
	w.stdinLog = filepath.Join(w.root, "claude-stdin.txt")
	fake := filepath.Join(w.root, "fake-claude.sh")
	script := fmt.Sprintf("#!/bin/sh\nfor a; do last=$a; done\nprintf '%%s' \"$last\" > %q\nexec cat >> %q\n", w.argFile, w.stdinLog)
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		return err
	}
	sock := fmt.Sprintf("coorddone-%d-%d", os.Getpid(), time.Now().UnixNano())
	w.t.Setenv("COORD_DATA", filepath.Join(w.root, "data"))
	w.t.Setenv("COORD_VAULT", w.vault)
	w.t.Setenv("COORD_TMUX_SOCKET", sock)
	w.t.Setenv("COORD_CLAUDE", fake)
	w.t.Setenv("COORD_TH", "th")
	w.t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	w.cfg = cfg
	svc, err := tasks.New(cfg)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { svc.Close() })
	w.svc = svc
	w.th = th.Client{Bin: cfg.ThBin, Board: filepath.Join(cfg.DataDir, ".taskhound.yaml")}
	done.PollInterval = 50 * time.Millisecond
	done.CaptureTimeout = 10 * time.Second
	return nil
}

func (w *world) create(id, title, prompt string) error {
	t, err := w.svc.Create(context.Background(), model.NewTaskInput{Title: title, Prompt: prompt, RepoPath: w.repo})
	if err != nil {
		return err
	}
	if t.ID != id {
		return fmt.Errorf("created %s, want %s", t.ID, id)
	}
	return nil
}

func (w *world) runningTask(id, title string) error {
	if err := w.create(id, title, "build it"); err != nil {
		return err
	}
	return w.waitFor("fake claude boot", 10*time.Second, func() bool { return strings.Contains(w.read(w.argFile), "build it") })
}

func (w *world) get(id string) (model.Task, error) { return w.svc.Get(context.Background(), id) }

func (w *world) inboxItem(id, kind string) error {
	_, err := inbox.New(w.svc.Store().DB()).Add(context.Background(), id, kind, "please look", "")
	return err
}

func (w *world) promptCount() int { return strings.Count(w.read(w.stdinLog), "capture-session") }

func (w *world) pressDone(id string, capture, hook bool) error {
	stop := make(chan struct{})
	defer close(stop)
	w.hookFired.Store(false)
	if hook {
		before := w.promptCount()
		go func() { // stands in for the Claude Code Stop hook writing coord.db
			for {
				select {
				case <-stop:
					return
				case <-time.After(50 * time.Millisecond):
				}
				if w.promptCount() > before {
					_ = w.svc.Store().Update(context.Background(), id, map[string]any{
						"state": "idle", "state_at": time.Now().Add(2 * time.Second).UTC().Format(time.RFC3339)})
					w.hookFired.Store(true)
					return
				}
			}
		}()
	}
	w.doneErr = done.New(w.svc).Done(context.Background(), id, capture)
	return nil
}

func (w *world) succeeded() error { return w.doneErr }

func (w *world) failedMentioning(sub string) error {
	if w.doneErr == nil || !strings.Contains(w.doneErr.Error(), sub) {
		return fmt.Errorf("done error = %v, want one mentioning %q", w.doneErr, sub)
	}
	return nil
}

func (w *world) sentPrompt(id, sub string) error {
	return w.waitFor("done prompt in the session", 5*time.Second, func() bool {
		log := w.read(w.stdinLog)
		return strings.Contains(log, sub) && strings.Contains(log, "is done and this session will be closed")
	})
}

func (w *world) sentPromptN(id string, n int) error {
	if got := w.promptCount(); got != n {
		return fmt.Errorf("done prompt sent %d times, want %d", got, n)
	}
	return nil
}

func (w *world) notSent(id string) error {
	if strings.Contains(w.read(w.stdinLog), "capture-session") {
		return fmt.Errorf("done prompt was sent:\n%s", w.read(w.stdinLog))
	}
	return nil
}

func (w *world) waitedForIdle() error {
	if !w.hookFired.Load() {
		return fmt.Errorf("Done returned before the Stop hook fired")
	}
	var payload string
	err := w.svc.Store().DB().QueryRow(`SELECT payload FROM events WHERE kind='done-captured' ORDER BY id DESC LIMIT 1`).Scan(&payload)
	if err != nil {
		return err
	}
	if payload != "" {
		return fmt.Errorf("capture timed out: %s", payload)
	}
	return nil
}

func (w *world) row(id string) (string, string, string, string) {
	var wt, br, sess, stage string
	_ = w.svc.Store().DB().QueryRow(`SELECT worktree, branch, tmux_session, stage FROM tasks WHERE id=?`, id).Scan(&wt, &br, &sess, &stage)
	return wt, br, sess, stage
}

func (w *world) sessionLive(id string) bool {
	_, _, sess, _ := w.row(id)
	return exec.Command("tmux", w.cfg.TmuxArgs("has-session", "-t", "="+sess)...).Run() == nil
}

func (w *world) sessionGone(id string) error {
	if w.sessionLive(id) {
		return fmt.Errorf("session of %s still live", id)
	}
	return nil
}

func (w *world) sessionStillLive(id string) error {
	if !w.sessionLive(id) {
		return fmt.Errorf("session of %s is gone", id)
	}
	return nil
}

func (w *world) worktreeRemoved(id string) error {
	wt, _, _, _ := w.row(id)
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		return fmt.Errorf("worktree %s still exists (%v)", wt, err)
	}
	if list := w.sh(w.repo, "git", "worktree", "list"); strings.Contains(list, filepath.Base(wt)) {
		return fmt.Errorf("worktree still registered:\n%s", list)
	}
	return nil
}

func (w *world) worktreeHas(id, file string) error {
	wt, _, _, _ := w.row(id)
	if _, err := os.Stat(filepath.Join(wt, file)); err != nil {
		return err
	}
	return nil
}

func (w *world) branchExists(id string) error {
	_, br, _, _ := w.row(id)
	if br == "" {
		return fmt.Errorf("no branch recorded")
	}
	if err := exec.Command("git", "-C", w.repo, "rev-parse", "--verify", "refs/heads/"+br).Run(); err != nil {
		return fmt.Errorf("branch %s is gone", br)
	}
	return nil
}

func (w *world) thStatus(id string) (string, error) {
	is, err := w.th.List(context.Background(), "")
	if err != nil {
		return "", err
	}
	for _, i := range is {
		if i.ID == id {
			return i.Status, nil
		}
	}
	return "", fmt.Errorf("%s not on the board", id)
}

func (w *world) thDone(id string) error {
	st, err := w.thStatus(id)
	if err != nil {
		return err
	}
	if st != "done" {
		return fmt.Errorf("th status of %s = %q, want done", id, st)
	}
	return nil
}

func (w *world) thNotDone(id string) error {
	st, err := w.thStatus(id)
	if err != nil {
		return err
	}
	if st == "done" {
		return fmt.Errorf("th status of %s is done", id)
	}
	return nil
}

func (w *world) stageIs(id, want string) error {
	if _, _, _, st := w.row(id); st != want {
		return fmt.Errorf("stage of %s = %q, want %q", id, st, want)
	}
	return nil
}

func (w *world) openItems(id string, want int) error {
	var n int
	if err := w.svc.Store().DB().QueryRow(`SELECT count(*) FROM inbox WHERE task_id=? AND resolved_at=''`, id).Scan(&n); err != nil {
		return err
	}
	if n != want {
		return fmt.Errorf("%s has %d open inbox items, want %d", id, n, want)
	}
	return nil
}

func (w *world) noOpenItems(id string) error { return w.openItems(id, 0) }

func (w *world) eventPayload(kind, id, sub string) error {
	var payload string
	err := w.svc.Store().DB().QueryRow(`SELECT payload FROM events WHERE task_id=? AND kind=? ORDER BY id DESC LIMIT 1`, id, kind).Scan(&payload)
	if err != nil {
		return fmt.Errorf("no %s event for %s: %w", kind, id, err)
	}
	if !strings.Contains(payload, sub) {
		return fmt.Errorf("%s event payload %q lacks %q", kind, payload, sub)
	}
	return nil
}

func (w *world) dirtyFile(id, name string) error {
	wt, _, _, _ := w.row(id)
	return os.WriteFile(filepath.Join(wt, name), []byte("x\n"), 0o644)
}

func (w *world) commitFile(name, id string) error {
	wt, _, _, _ := w.row(id)
	w.sh(wt, "git", "add", name)
	w.sh(wt, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "add "+name)
	return nil
}

func (w *world) vaultNote(rel, heading, body string) error {
	p := filepath.Join(w.vault, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte("# "+heading+"\n\n"+body+"\n"), 0o644)
}

func (w *world) bootContains(id, sub string) error {
	b := w.read(filepath.Join(w.cfg.DataDir, "tasks", id, "boot.md"))
	if !strings.Contains(b, sub) {
		return fmt.Errorf("boot.md of %s lacks %q:\n%s", id, sub, b)
	}
	return nil
}

func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &world{}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*w = world{t: t}
				return ctx, nil
			})
			sc.Step(`^a repo, a temp vault and a fake claude that echoes its input$`, w.setup)
			sc.Step(`^a running task "([^"]*)" titled "([^"]*)"$`, w.runningTask)
			sc.Step(`^"([^"]*)" has an open "([^"]*)" inbox item$`, w.inboxItem)
			sc.Step(`^I press Done on "([^"]*)" with capture while the Stop hook fires$`, func(id string) error { return w.pressDone(id, true, true) })
			sc.Step(`^I press Done on "([^"]*)" without capture$`, func(id string) error { return w.pressDone(id, false, false) })
			sc.Step(`^Done succeeded$`, w.succeeded)
			sc.Step(`^Done failed mentioning "([^"]*)"$`, w.failedMentioning)
			sc.Step(`^the session of "([^"]*)" was sent the done prompt mentioning "([^"]*)"$`, w.sentPrompt)
			sc.Step(`^the session of "([^"]*)" was sent the done prompt (\d+) times?$`, w.sentPromptN)
			sc.Step(`^the session of "([^"]*)" was not sent the done prompt$`, w.notSent)
			sc.Step(`^Done waited for the worker to go idle$`, w.waitedForIdle)
			sc.Step(`^the tmux session of "([^"]*)" is gone$`, w.sessionGone)
			sc.Step(`^the tmux session of "([^"]*)" is still live$`, w.sessionStillLive)
			sc.Step(`^the worktree of "([^"]*)" is removed$`, w.worktreeRemoved)
			sc.Step(`^the worktree of "([^"]*)" still exists with "([^"]*)"$`, w.worktreeHas)
			sc.Step(`^the branch of "([^"]*)" still exists$`, w.branchExists)
			sc.Step(`^the th issue "([^"]*)" is done$`, w.thDone)
			sc.Step(`^the th issue "([^"]*)" is not done$`, w.thNotDone)
			sc.Step(`^the stage of "([^"]*)" is "([^"]*)"$`, w.stageIs)
			sc.Step(`^"([^"]*)" has no open inbox items$`, w.noOpenItems)
			sc.Step(`^"([^"]*)" has (\d+) open inbox items?$`, w.openItems)
			sc.Step(`^a "([^"]*)" event for "([^"]*)" has payload containing '([^']*)'$`, w.eventPayload)
			sc.Step(`^the worktree of "([^"]*)" has an uncommitted file "([^"]*)"$`, w.dirtyFile)
			sc.Step(`^the file "([^"]*)" is committed in the worktree of "([^"]*)"$`, w.commitFile)
			sc.Step(`^the vault has a note "([^"]*)" with heading "([^"]*)" and body "([^"]*)"$`, w.vaultNote)
			sc.Step(`^I create a task "([^"]*)" titled "([^"]*)" with prompt "([^"]*)"$`, w.create)
			sc.Step(`^the boot prompt of "([^"]*)" contains "([^"]*)"$`, w.bootContains)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"features"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
