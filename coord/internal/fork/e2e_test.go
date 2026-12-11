package fork_test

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
	"github.com/iszlai/tools/coord/internal/fork"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/tasks"
	"github.com/iszlai/tools/coord/internal/th"
)

type world struct {
	t       *testing.T
	root    string
	repo    string
	cfg     config.Config
	svc     *tasks.Service
	fk      *fork.Service
	th      th.Client
	forkErr error
	show    string
	sendErr error
	sendAll []error
}

func (w *world) sh(dir, name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}

func (w *world) setup() error {
	w.root = w.t.TempDir()
	data := filepath.Join(w.root, "data")
	w.repo = filepath.Join(w.root, "repo")
	if err := os.MkdirAll(w.repo, 0o755); err != nil {
		return err
	}
	w.sh(w.repo, "git", "init", "-q", "-b", "main")
	w.sh(w.repo, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")
	fakeClaude := filepath.Join(w.root, "claude.sh")
	if err := os.WriteFile(fakeClaude, []byte("#!/bin/sh\nexec cat\n"), 0o755); err != nil {
		return err
	}
	sock := fmt.Sprintf("coordfork-%d-%d", os.Getpid(), time.Now().UnixNano())
	w.cfg = config.Config{
		DataDir: data, WorktreeRoot: filepath.Join(data, "worktrees"), DBPath: filepath.Join(data, "coord.db"),
		ThBin: "th", TmuxBin: "tmux", TmuxSocket: sock, ClaudeCmd: []string{fakeClaude},
	}
	w.t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	svc, err := tasks.New(w.cfg)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { svc.Close() })
	w.svc = svc
	w.fk = fork.New(svc)
	w.th = th.Client{Bin: w.cfg.ThBin, Board: filepath.Join(data, ".taskhound.yaml")}
	return nil
}

func (w *world) task(id, title string) error {
	t, err := w.svc.Create(context.Background(), model.NewTaskInput{Title: title, Prompt: "do it", RepoPath: w.repo})
	if err != nil {
		return err
	}
	if t.ID != id {
		return fmt.Errorf("created %s, want %s", t.ID, id)
	}
	return nil
}

func (w *world) get(id string) (model.Task, error) { return w.svc.Get(context.Background(), id) }

func (w *world) forks(parent, title, rel string) error {
	_, w.forkErr = w.fk.Fork(context.Background(), fork.Input{ParentID: parent, Title: title, Relation: rel})
	return nil
}

func (w *world) forkFailed(sub string) error {
	if w.forkErr == nil || !strings.Contains(w.forkErr.Error(), sub) {
		return fmt.Errorf("fork error = %v, want one mentioning %q", w.forkErr, sub)
	}
	return nil
}

func (w *world) isChild(child, parent string) error {
	if w.forkErr != nil {
		return w.forkErr
	}
	c, err := w.get(child)
	if err != nil {
		return err
	}
	p, err := w.get(parent)
	if err != nil {
		return err
	}
	if c.ParentID != parent {
		return fmt.Errorf("parent_id = %q, want %q", c.ParentID, parent)
	}
	if c.Worktree == "" || c.Worktree == p.Worktree || c.Branch == "" || c.Branch == p.Branch || c.TmuxSession == p.TmuxSession {
		return fmt.Errorf("child shares parent's worktree/branch/session: %+v vs %+v", c, p)
	}
	if st, err := os.Stat(c.Worktree); err != nil || !st.IsDir() {
		return fmt.Errorf("worktree %s missing", c.Worktree)
	}
	if !c.SessionLive {
		return fmt.Errorf("session of %s not live", child)
	}
	return nil
}

func (w *world) bootContains(id, sub string) error {
	b, err := os.ReadFile(filepath.Join(w.cfg.DataDir, "tasks", id, "boot.md"))
	if err != nil {
		return err
	}
	if !strings.Contains(string(b), sub) {
		return fmt.Errorf("boot.md of %s lacks %q:\n%s", id, sub, b)
	}
	return nil
}

func (w *world) blockedBy(id, want string) error {
	d, err := w.th.Show(context.Background(), id)
	if err != nil {
		return err
	}
	got := strings.Join(d.BlockedBy, ",")
	if want == "nothing" {
		want = ""
	}
	if got != want {
		return fmt.Errorf("%s blocked_by = %q, want %q", id, got, want)
	}
	return nil
}

func (w *world) thComment(id, sub string) error {
	d, err := w.th.Show(context.Background(), id)
	if err != nil {
		return err
	}
	for _, c := range d.Comments {
		if strings.Contains(c.Body, sub) {
			return nil
		}
	}
	return fmt.Errorf("%s has no comment containing %q: %+v", id, sub, d.Comments)
}

func (w *world) handoff(id, text string) error {
	p := filepath.Join(w.cfg.DataDir, "tasks", id, "handoff.md")
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(b, []byte("\n"+text+"\n")...), 0o644)
}

func (w *world) runShow(id string) error {
	out, err := w.fk.Show(context.Background(), id)
	w.show = out
	return err
}

func (w *world) showContains(sub string) error {
	if !strings.Contains(w.show, sub) {
		return fmt.Errorf("show output lacks %q:\n%s", sub, w.show)
	}
	return nil
}

func (w *world) workerState(id, state string) error {
	return w.svc.Store().Update(context.Background(), id, map[string]any{"state": state})
}

func (w *world) setStage(id, stage string) error {
	return w.svc.Store().Update(context.Background(), id, map[string]any{"stage": stage})
}

func (w *world) msg(from, to, body string) error {
	_, w.sendErr = w.fk.Send(context.Background(), from, to, body)
	return nil
}

func (w *world) msgN(from, to string, n int) error {
	w.sendAll = nil
	for i := range n {
		_, err := w.fk.Send(context.Background(), from, to, fmt.Sprintf("note %d", i))
		w.sendAll = append(w.sendAll, err)
	}
	return nil
}

func (w *world) allAccepted() error {
	for _, e := range w.sendAll {
		if e != nil {
			return e
		}
	}
	return nil
}

func (w *world) refused(sub string) error {
	if w.sendErr == nil || !strings.Contains(w.sendErr.Error(), sub) {
		return fmt.Errorf("send error = %v, want one mentioning %q", w.sendErr, sub)
	}
	return nil
}

func (w *world) pass() error { return w.fk.Tick(context.Background()) }

func (w *world) count(q string, args ...any) (int, error) {
	var n int
	err := w.svc.Store().DB().QueryRow(q, args...).Scan(&n)
	return n, err
}

func (w *world) undelivered(id string, want int) error {
	n, err := w.count(`SELECT count(*) FROM messages WHERE to_task=? AND delivered_at=''`, id)
	if err != nil {
		return err
	}
	if n != want {
		return fmt.Errorf("%s has %d undelivered messages, want %d", id, n, want)
	}
	return nil
}

func (w *world) receivedFrom(id string, want int, from string) error {
	n, err := w.count(`SELECT count(*) FROM messages WHERE to_task=? AND from_task=?`, id, from)
	if err != nil {
		return err
	}
	if n != want {
		return fmt.Errorf("%s received %d messages from %s, want %d", id, n, from, want)
	}
	return nil
}

func (w *world) pane(id string) string {
	out, _ := exec.Command("tmux", w.cfg.TmuxArgs("capture-pane", "-p", "-J", "-t", "=coord-"+id+":", "-S", "-200")...).CombinedOutput()
	return string(out)
}

func (w *world) shows(id, sub string) error {
	var last string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(150 * time.Millisecond) {
		last = w.pane(id)
		if strings.Contains(last, sub) {
			return nil
		}
	}
	return fmt.Errorf("session %s never showed %q; pane:\n%s", id, sub, last)
}

func (w *world) notShows(id, sub string) error {
	time.Sleep(600 * time.Millisecond) // give a wrongly typed message time to appear
	if p := w.pane(id); strings.Contains(p, sub) {
		return fmt.Errorf("session %s shows %q but must not:\n%s", id, sub, p)
	}
	return nil
}

func (w *world) stateIs(id, want string) error {
	t, err := w.get(id)
	if err != nil {
		return err
	}
	if t.State != want {
		return fmt.Errorf("%s state = %q, want %q", id, t.State, want)
	}
	return nil
}

func (w *world) inboxSaying(kind, detail string) error {
	items, err := inbox.New(w.svc.Store().DB()).Open(context.Background())
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Kind == kind && it.Detail == detail {
			return nil
		}
	}
	return fmt.Errorf("no open %s item saying %q: %+v", kind, detail, items)
}

func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &world{}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*w = world{t: t}
				return ctx, nil
			})
			sc.Step(`^a repo and a fake claude that just echoes its input$`, func() error { return w.setup() })
			sc.Step(`^a task "([^"]*)" titled "([^"]*)"$`, w.task)
			sc.Step(`^"([^"]*)" forks "([^"]*)" with relation "([^"]*)"$`, w.forks)
			sc.Step(`^forking failed mentioning "([^"]*)"$`, w.forkFailed)
			sc.Step(`^"([^"]*)" is a child of "([^"]*)" with its own worktree, branch and live session$`, w.isChild)
			sc.Step(`^the boot prompt of "([^"]*)" contains "([^"]*)"$`, w.bootContains)
			sc.Step(`^"([^"]*)" is blocked by "([^"]*)"$`, w.blockedBy)
			sc.Step(`^"([^"]*)" has a th comment containing "([^"]*)"$`, w.thComment)
			sc.Step(`^the handoff of "([^"]*)" says "([^"]*)"$`, w.handoff)
			sc.Step(`^I run show for "([^"]*)"$`, w.runShow)
			sc.Step(`^the show output contains "([^"]*)"$`, w.showContains)
			sc.Step(`^the worker of "([^"]*)" is "([^"]*)"$`, w.workerState)
			sc.Step(`^"([^"]*)" has state "([^"]*)"$`, w.stateIs)
			sc.Step(`^the stage of "([^"]*)" becomes "([^"]*)"$`, w.setStage)
			sc.Step(`^"([^"]*)" messages "([^"]*)" saying "([^"]*)"$`, w.msg)
			sc.Step(`^"([^"]*)" messages "([^"]*)" (\d+) times$`, w.msgN)
			sc.Step(`^every message was accepted$`, w.allAccepted)
			sc.Step(`^the message was refused mentioning "([^"]*)"$`, w.refused)
			sc.Step(`^coord runs a delivery pass$`, w.pass)
			sc.Step(`^"([^"]*)" has (\d+) undelivered messages?$`, w.undelivered)
			sc.Step(`^"([^"]*)" has received (\d+) messages? from "([^"]*)"$`, w.receivedFrom)
			sc.Step(`^the session of "([^"]*)" shows "([^"]*)"$`, w.shows)
			sc.Step(`^the session of "([^"]*)" does not show "([^"]*)"$`, w.notShows)
			sc.Step(`^the inbox has an open "([^"]*)" item saying "([^"]*)"$`, w.inboxSaying)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"features"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
