package lifecycle_test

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
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/lifecycle"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/tasks"
)

const ownPR = "https://github.com/acme/widgets/pull/12"

type world struct {
	t      *testing.T
	root   string
	ghDir  string
	cfg    config.Config
	svc    *tasks.Service
	lc     *lifecycle.Service
	inbox  *inbox.Inbox
	id     string
	actErr error
}

func (w *world) sh(dir, name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}

func (w *world) setup(id, linear, stage string, pr int) error {
	w.root = w.t.TempDir()
	data := filepath.Join(w.root, "data")
	repo := filepath.Join(w.root, "repo")
	w.ghDir = filepath.Join(w.root, "gh")
	for _, d := range []string{repo, w.ghDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	w.sh(repo, "git", "init", "-q", "-b", "main")
	w.sh(repo, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")
	fakeClaude := filepath.Join(w.root, "claude.sh")
	if err := os.WriteFile(fakeClaude, []byte("#!/bin/sh\nexec cat\n"), 0o755); err != nil {
		return err
	}
	fakeGh := filepath.Join(w.root, "gh.sh")
	script := fmt.Sprintf(`#!/bin/sh
d=%q
case "$1 $2" in
"pr merge")
  [ -e "$d/merge_fail" ] && { cat "$d/merge_fail" >&2; exit 1; }
  echo "$*" >> "$d/calls.log" ;;
"pr view") n=${3##*/}; cat "$d/view-$n.json" 2>/dev/null || echo '{"state":"OPEN"}' ;;
*) echo "unexpected: $*" >&2; exit 2 ;;
esac
`, w.ghDir)
	if err := os.WriteFile(fakeGh, []byte(script), 0o755); err != nil {
		return err
	}
	sock := fmt.Sprintf("coordlc-%d-%d", os.Getpid(), time.Now().UnixNano())
	w.cfg = config.Config{
		DataDir: data, WorktreeRoot: filepath.Join(data, "worktrees"), DBPath: filepath.Join(data, "coord.db"),
		ThBin: "th", TmuxBin: "tmux", TmuxSocket: sock,
		ClaudeCmd: []string{fakeClaude}, GhBin: fakeGh, DeployCmd: "deploy-tool -t {linear}",
	}
	w.t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	svc, err := tasks.New(w.cfg)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { svc.Close() })
	w.svc = svc
	w.inbox = inbox.New(svc.Store().DB())
	t, err := svc.Create(context.Background(), model.NewTaskInput{Title: "Ship it", Prompt: "do it", RepoPath: repo})
	if err != nil {
		return err
	}
	if t.ID != id {
		return fmt.Errorf("created %s, want %s", t.ID, id)
	}
	w.id = id
	if err := svc.Store().Update(context.Background(), id, map[string]any{
		"linear_id": linear, "stage": stage, "pr_number": pr, "pr_url": ownPR,
	}); err != nil {
		return err
	}
	w.lc = lifecycle.New(svc, w.cfg)
	w.lc.Shell = []string{"cat"} // a "shell" that never executes what is typed: it only echoes it
	return nil
}

func (w *world) put(name, body string) error {
	return os.WriteFile(filepath.Join(w.ghDir, name), []byte(body), 0o644)
}

func (w *world) tmux(args ...string) string {
	out, _ := exec.Command("tmux", w.cfg.TmuxArgs(args...)...).CombinedOutput()
	return string(out)
}

func (w *world) pane(window string) string {
	return w.tmux("capture-pane", "-p", "-J", "-S", "-200", "-t", "=coord-"+w.id+":"+window)
}

func (w *world) waitPane(window, sub string) error {
	var last string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(150 * time.Millisecond) {
		if last = w.pane(window); strings.Contains(last, sub) {
			return nil
		}
	}
	return fmt.Errorf("%s window never showed %q; pane:\n%s", window, sub, last)
}

func (w *world) openItems(kind string) ([]model.InboxItem, error) {
	items, err := w.inbox.Open(context.Background())
	var out []model.InboxItem
	for _, it := range items {
		if it.Kind == kind {
			out = append(out, it)
		}
	}
	return out, err
}

func (w *world) key(it model.InboxItem) string {
	var k string
	_ = w.svc.Store().DB().QueryRow(`SELECT dedupe_key FROM inbox WHERE id=?`, it.ID).Scan(&k)
	return k
}

func (w *world) inboxHas(kind, key string) error {
	_, err := w.inbox.Add(context.Background(), w.id, kind, "Ready to merge", key)
	return err
}

func (w *world) merge() error {
	w.actErr = w.lc.Merge(context.Background(), w.id)
	return nil
}

func (w *world) ghCalled(sub string) error {
	b, _ := os.ReadFile(filepath.Join(w.ghDir, "calls.log"))
	if !strings.Contains(string(b), sub) {
		return fmt.Errorf("gh calls %q do not contain %q (action error: %v)", b, sub, w.actErr)
	}
	return nil
}

func (w *world) stage(want string) error {
	t, err := w.svc.Get(context.Background(), w.id)
	if err != nil {
		return err
	}
	if t.Stage != want {
		return fmt.Errorf("stage %q, want %q (action error: %v)", t.Stage, want, w.actErr)
	}
	return nil
}

func (w *world) setStage(s string) error {
	return w.svc.Store().Update(context.Background(), w.id, map[string]any{"stage": s})
}

func (w *world) refuses(msg string) error { return w.put("merge_fail", msg) }

func (w *world) failedWith(sub string) error {
	if w.actErr == nil || !strings.Contains(w.actErr.Error(), sub) {
		return fmt.Errorf("action error = %v, want it to contain %q", w.actErr, sub)
	}
	return nil
}

func (w *world) tick() error { w.lc.Tick(context.Background()); return nil }

func (w *world) startDeploy() error {
	w.actErr = w.lc.StartDeploy(context.Background(), w.id)
	return w.actErr
}

func (w *world) count(n int, kind string) error {
	items, err := w.openItems(kind)
	if err != nil {
		return err
	}
	if len(items) != n {
		return fmt.Errorf("%d open %s items, want %d: %+v", len(items), kind, n, items)
	}
	return nil
}

func (w *world) countSaying(n int, kind, detail string) error {
	items, _ := w.openItems(kind)
	if len(items) != n || (n > 0 && items[0].Detail != detail) {
		return fmt.Errorf("open %s items = %+v, want %d saying %q", kind, items, n, detail)
	}
	return nil
}

func (w *world) countKey(n int, kind, key string) error {
	items, _ := w.openItems(kind)
	if len(items) != n {
		return fmt.Errorf("open %s items = %+v, want %d", kind, items, n)
	}
	for _, it := range items {
		if got := w.key(it); got != key {
			return fmt.Errorf("dedupe key %q, want %q", got, key)
		}
	}
	return nil
}

func (w *world) deployShowsOnce(line string) error {
	if err := w.waitPane("deploy", line); err != nil {
		return err
	}
	time.Sleep(400 * time.Millisecond) // an executed line would be echoed a second time by the cat "shell"
	if n := strings.Count(w.pane("deploy"), line); n != 1 {
		return fmt.Errorf("deploy line shown %d times, want 1 (typed, not executed)", n)
	}
	return nil
}

func (w *world) windowExists(name string) error {
	if !strings.Contains(w.tmux("list-windows", "-t", "=coord-"+w.id+":", "-F", "#{window_name}"), name) {
		return fmt.Errorf("no %s window", name)
	}
	return nil
}

func (w *world) currentWindow(name string) error {
	got := strings.TrimSpace(w.tmux("display-message", "-p", "-t", "=coord-"+w.id+":", "#{window_name}"))
	if got != name {
		return fmt.Errorf("current window %q, want %q", got, name)
	}
	return nil
}

func (w *world) tickNoDeploy() error {
	w.lc.Tick(context.Background())
	return w.count(0, "needs-deploy")
}

func (w *world) deployPrints() error {
	target := "=coord-" + w.id + ":deploy"
	w.tmux("send-keys", "-t", target, "C-u")
	w.tmux("send-keys", "-t", target, "-l", "echo https://github.com/acme/k8s/pull/77 https://github.com/acme/k8s/pull/78 "+ownPR+" https://github.com/acme/k8s/pull/77")
	w.tmux("send-keys", "-t", target, "Enter")
	return w.waitPane("deploy", "pull/78")
}

func (w *world) deployPRs(want string) error {
	t, err := w.svc.Get(context.Background(), w.id)
	if err != nil {
		return err
	}
	if t.DeployPRURL != want {
		return fmt.Errorf("deploy PRs %q, want %q", t.DeployPRURL, want)
	}
	return nil
}

func (w *world) ghMerged(n int) error {
	return w.put(fmt.Sprintf("view-%d.json", n), `{"state":"MERGED","reviewDecision":"APPROVED","mergedAt":"2026-01-01T00:00:00Z"}`)
}

func (w *world) verify() error {
	w.actErr = w.lc.Verify(context.Background(), w.id)
	return w.actErr
}

func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &world{}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				w = &world{t: t}
				return ctx, nil
			})
			sc.Step(`^a task "([^"]*)" with Linear id "([^"]*)" at stage "([^"]*)" with PR #(\d+), a fake gh and a private tmux$`,
				func(id, lin, st string, pr int) error { return w.setup(id, lin, st, pr) })
			sc.Step(`^the inbox has a "([^"]*)" item with key "([^"]*)"$`, func(k, key string) error { return w.inboxHas(k, key) })
			sc.Step(`^I merge "([^"]*)"$`, func(string) error { return w.merge() })
			sc.Step(`^gh was called with "([^"]*)"$`, func(s string) error { return w.ghCalled(s) })
			sc.Step(`^the stage of "([^"]*)" is "([^"]*)"$`, func(_, s string) error { return w.stage(s) })
			sc.Step(`^the stage of "([^"]*)" is set to "([^"]*)"$`, func(_, s string) error { return w.setStage(s) })
			sc.Step(`^gh refuses to merge with "([^"]*)"$`, func(m string) error { return w.refuses(m) })
			sc.Step(`^the action failed saying "([^"]*)"$`, func(s string) error { return w.failedWith(s) })
			sc.Step(`^the lifecycle ticks$`, func() error { return w.tick() })
			sc.Step(`^I start the deploy of "([^"]*)"$`, func(string) error { return w.startDeploy() })
			sc.Step(`^the inbox has (\d+) open "([^"]*)" items?$`, func(n int, k string) error { return w.count(n, k) })
			sc.Step(`^the inbox has (\d+) open "([^"]*)" items? saying "([^"]*)"$`, func(n int, k, d string) error { return w.countSaying(n, k, d) })
			sc.Step(`^the inbox has (\d+) open "([^"]*)" items? with key "([^"]*)"$`, func(n int, k, key string) error { return w.countKey(n, k, key) })
			sc.Step(`^the deploy window shows "([^"]*)" exactly once$`, func(l string) error { return w.deployShowsOnce(l) })
			sc.Step(`^the claude window exists$`, func() error { return w.windowExists("claude") })
			sc.Step(`^the deploy window is the current window$`, func() error { return w.currentWindow("deploy") })
			sc.Step(`^the lifecycle ticks without raising needs-deploy again$`, func() error { return w.tickNoDeploy() })
			sc.Step(`^the deploy window prints "[^"]*" and "[^"]*" and the own PR$`, func() error { return w.deployPrints() })
			sc.Step(`^the deploy PRs of "([^"]*)" are "([^"]*)"$`, func(_, u string) error { return w.deployPRs(u) })
			sc.Step(`^GitHub reports deploy PR (\d+) as merged$`, func(n int) error { return w.ghMerged(n) })
			sc.Step(`^I verify "([^"]*)"$`, func(string) error { return w.verify() })
			sc.Step(`^the claude window shows "([^"]*)"$`, func(s string) error { return w.waitPane("claude", s) })
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"features"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}

func TestDetectEnv(t *testing.T) {
	for in, want := range map[string]string{
		"":                                      "live",
		"https://github.com/a/k8s/pull/1":       "live",
		"deploy/staging-x and sandbox":          "sandbox",
		"unstable then staging, sandbox, live!": "live",
		"unstable only":                         "unstable",
	} {
		got := lifecycle.DetectEnv(in, "live")
		if got != want {
			t.Errorf("DetectEnv(%q) = %q, want %q", in, got, want)
		}
	}
}
