package prwatch_test

import (
	"context"
	"encoding/json"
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
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/prwatch"
	"github.com/iszlai/tools/coord/internal/tasks"
)

type world struct {
	t      *testing.T
	root   string
	ghDir  string
	cfg    config.Config
	svc    *tasks.Service
	w      *prwatch.Watcher
	inbox  *inbox.Inbox
	task   model.Task
	chkErr error
}

func (w *world) sh(dir, name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}

func (w *world) setup(id string) error {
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
[ -e "$d/broken" ] && { echo "gh: not logged in" >&2; exit 4; }
case "$1 $2" in
"pr list") cat "$d/list.json" ;;
"pr view") case "$3" in */pull/*) cat "$d/view-${3##*/}.json" ;; *) cat "$d/view.json" ;; esac ;;
"api user") echo me ;;
"api graphql") cat "$d/threads.json" ;;
*) echo "unexpected: $*" >&2; exit 2 ;;
esac
`, w.ghDir)
	if err := os.WriteFile(fakeGh, []byte(script), 0o755); err != nil {
		return err
	}
	sock := fmt.Sprintf("coordpr-%d-%d", os.Getpid(), time.Now().UnixNano())
	w.cfg = config.Config{
		DataDir: data, WorktreeRoot: filepath.Join(data, "worktrees"), DBPath: filepath.Join(data, "coord.db"),
		ThBin: "th", TmuxBin: "tmux", TmuxSocket: sock,
		ClaudeCmd: []string{fakeClaude}, GhBin: fakeGh,
	}
	w.t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	svc, err := tasks.New(w.cfg)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { svc.Close() })
	w.svc = svc
	w.inbox = inbox.New(svc.Store().DB())
	w.w = prwatch.New(svc, w.inbox, w.cfg)
	t, err := svc.Create(context.Background(), model.NewTaskInput{Title: "PR thing", Prompt: "do it", RepoPath: repo})
	if err != nil {
		return err
	}
	if t.ID != id {
		return fmt.Errorf("created %s, want %s", t.ID, id)
	}
	w.task = t
	return nil
}

func (w *world) put(name, body string) error {
	return os.WriteFile(filepath.Join(w.ghDir, name), []byte(body), 0o644)
}

func (w *world) noPR() error { return w.put("list.json", "[]") }

func (w *world) hasPR(n int, state, review, ci string, threads int) error {
	url := fmt.Sprintf("https://github.com/acme/widgets/pull/%d", n)
	if err := w.put("list.json", fmt.Sprintf(`[{"number":%d,"url":%q,"state":%q}]`, n, url, state)); err != nil {
		return err
	}
	checks := "[]"
	switch ci {
	case "SUCCESS":
		checks = `[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"SUCCESS"},{"__typename":"StatusContext","state":"SUCCESS"}]`
	case "FAILURE":
		checks = `[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"SUCCESS"},{"__typename":"CheckRun","status":"COMPLETED","conclusion":"FAILURE"},{"__typename":"CheckRun","status":"IN_PROGRESS","conclusion":""}]`
	case "PENDING":
		checks = `[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"SUCCESS"},{"__typename":"CheckRun","status":"IN_PROGRESS","conclusion":""}]`
	}
	if err := w.put("view.json", fmt.Sprintf(`{"number":%d,"url":%q,"state":%q,"isDraft":false,"reviewDecision":%q,"statusCheckRollup":%s,"mergeStateStatus":"CLEAN","headRefName":%q}`,
		n, url, state, review, checks, w.task.Branch)); err != nil {
		return err
	}
	nodes := make([]string, 0, threads+1)
	nodes = append(nodes, `{"isResolved":true}`) // a resolved one is never counted
	for range threads {
		nodes = append(nodes, `{"isResolved":false}`)
	}
	return w.put("threads.json", fmt.Sprintf(`{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[%s]}}}}}`, strings.Join(nodes, ",")))
}

func (w *world) mentions(n int, state, author, when string) error {
	url := fmt.Sprintf("https://github.com/acme/other/pull/%d", n)
	t, err := w.svc.Get(context.Background(), w.task.ID)
	if err != nil {
		return err
	}
	created, err := time.Parse(time.RFC3339, t.CreatedAt)
	if err != nil {
		return err
	}
	merged := ""
	if state == "MERGED" {
		at := created.Add(time.Hour)
		if when == "before" {
			at = created.Add(-24 * time.Hour)
		}
		merged = at.UTC().Format(time.RFC3339)
	}
	if err := w.put("threads.json", `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]}}}}}`); err != nil {
		return err
	}
	if err := w.put(fmt.Sprintf("view-%d.json", n), fmt.Sprintf(`{"number":%d,"url":%q,"state":%q,"isDraft":false,"reviewDecision":"","statusCheckRollup":[],"mergeStateStatus":"CLEAN","headRefName":"other","mergedAt":%q,"author":{"login":%q}}`,
		n, url, state, merged, author)); err != nil {
		return err
	}
	return w.svc.Store().AddTaskPR(context.Background(), w.task.ID, url, n)
}

func (w *world) broken() error { return w.put("broken", "") }

func (w *world) conflicting(head string) error {
	b, err := os.ReadFile(filepath.Join(w.ghDir, "view.json"))
	if err != nil {
		return err
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	v["mergeStateStatus"], v["mergeable"], v["headRefOid"], v["baseRefName"] = "DIRTY", "CONFLICTING", head, "main"
	out, _ := json.Marshal(v)
	return w.put("view.json", string(out))
}

func (w *world) workerState(id, state string) error {
	return w.svc.Store().Update(context.Background(), id, map[string]any{"state": state})
}

func (w *world) conflictAsks(id string, n int) error {
	var got int
	err := w.svc.Store().DB().QueryRow(`SELECT count(*) FROM events WHERE task_id=? AND kind='conflict-nudge'`, id).Scan(&got)
	if err != nil {
		return err
	}
	if got != n {
		return fmt.Errorf("conflict requests = %d, want %d", got, n)
	}
	return nil
}

func (w *world) mergeState(id, want string) error {
	t, err := w.svc.Get(context.Background(), id)
	if err != nil {
		return err
	}
	if t.MergeState != want {
		return fmt.Errorf("merge state = %q, want %q", t.MergeState, want)
	}
	return nil
}

func (w *world) check(id string) error {
	t, err := w.w.CheckNow(context.Background(), id)
	w.chkErr = err
	if err == nil {
		w.task = t
	}
	return nil
}

func (w *world) checkFailed() error {
	if w.chkErr == nil {
		return fmt.Errorf("expected the check to report an error")
	}
	return nil
}

func (w *world) stage(id, want string) error {
	t, err := w.svc.Get(context.Background(), id)
	if err != nil {
		return err
	}
	if t.Stage != want {
		return fmt.Errorf("stage %q, want %q (check err: %v)", t.Stage, want, w.chkErr)
	}
	return nil
}

func (w *world) hasFields(id string, n int, state, ci, review string, unresolved int) error {
	t, err := w.svc.Get(context.Background(), id)
	if err != nil {
		return err
	}
	if t.PRNumber != n || t.PRState != state || t.CIState != ci || t.ReviewState != review || t.Unresolved != unresolved ||
		t.PRURL != fmt.Sprintf("https://github.com/acme/widgets/pull/%d", n) {
		return fmt.Errorf("got %+v (check err: %v)", t, w.chkErr)
	}
	return nil
}

func (w *world) open() ([]model.InboxItem, error) { return w.inbox.Open(context.Background()) }

func (w *world) inboxTotal(n int) error {
	items, err := w.open()
	if err != nil {
		return err
	}
	if len(items) != n {
		return fmt.Errorf("%d open items, want %d: %+v", len(items), n, items)
	}
	return nil
}

func (w *world) inboxKindCount(n int, kind string) error {
	items, err := w.open()
	if err != nil {
		return err
	}
	c := 0
	for _, it := range items {
		if it.Kind == kind {
			c++
		}
	}
	if c != n {
		return fmt.Errorf("%d open %s items, want %d: %+v", c, kind, n, items)
	}
	return nil
}

func (w *world) inboxSaying(n int, kind, detail string) error {
	items, err := w.open()
	if err != nil {
		return err
	}
	c := 0
	for _, it := range items {
		if it.Kind == kind && it.Detail == detail {
			c++
		}
	}
	if c != n {
		return fmt.Errorf("%d open %s items saying %q, want %d: %+v", c, kind, detail, n, items)
	}
	return nil
}

func (w *world) address(id string) error {
	t, err := w.svc.Get(context.Background(), id)
	if err != nil {
		return err
	}
	if t.PRNumber == 0 {
		return fmt.Errorf("no PR on task")
	}
	return w.svc.SendToSession(context.Background(), t.TmuxSession, prwatch.AddressPrompt(t))
}

func (w *world) sessionShows(id, sub string) error {
	session := "coord-" + id
	var last string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(150 * time.Millisecond) {
		out, _ := exec.Command("tmux", w.cfg.TmuxArgs("capture-pane", "-p", "-J", "-t", "="+session+":", "-S", "-200")...).CombinedOutput()
		last = string(out)
		if strings.Contains(last, sub) {
			return nil
		}
	}
	return fmt.Errorf("session %s never showed %q; pane:\n%s", session, sub, last)
}

func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &world{}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				w = &world{t: t}
				return ctx, nil
			})
			sc.Step(`^a task "([^"]*)" with a fake gh and a fake claude that just echoes its input$`, func(id string) error { return w.setup(id) })
			sc.Step(`^the conversation mentions PR #(\d+) "([^"]*)" by "([^"]*)"(?: merged (before|after) the task started)?$`, func(n int, state, author, when string) error { return w.mentions(n, state, author, when) })
			sc.Step(`^GitHub has no PR for the branch$`, func() error { return w.noPR() })
			sc.Step(`^GitHub has PR #(\d+) "([^"]*)" with review "([^"]*)" and CI "([^"]*)" and (\d+) unresolved threads?$`, func(n int, st, rv, ci string, th int) error { return w.hasPR(n, st, rv, ci, th) })
			sc.Step(`^gh is broken$`, func() error { return w.broken() })
			sc.Step(`^GitHub reports the PR as conflicting at head "([^"]*)"$`, func(h string) error { return w.conflicting(h) })
			sc.Step(`^the worker of "([^"]*)" is "([^"]*)"$`, func(id, st string) error { return w.workerState(id, st) })
			sc.Step(`^coord asked "([^"]*)" to resolve conflicts (\d+) times$`, func(id string, n int) error { return w.conflictAsks(id, n) })
			sc.Step(`^"([^"]*)" has merge state "([^"]*)"$`, func(id, st string) error { return w.mergeState(id, st) })
			sc.Step(`^coord checks the PR of "([^"]*)"$`, func(id string) error { return w.check(id) })
			sc.Step(`^the check reported an error$`, func() error { return w.checkFailed() })
			sc.Step(`^the stage of "([^"]*)" is "([^"]*)"$`, func(id, s string) error { return w.stage(id, s) })
			sc.Step(`^"([^"]*)" has PR #(\d+) state "([^"]*)" CI "([^"]*)" review "([^"]*)" unresolved (\d+)$`, func(id string, n int, st, ci, rv string, u int) error { return w.hasFields(id, n, st, ci, rv, u) })
			sc.Step(`^the inbox has (\d+) open items$`, func(n int) error { return w.inboxTotal(n) })
			sc.Step(`^the inbox has (\d+) open "([^"]*)" items?$`, func(n int, k string) error { return w.inboxKindCount(n, k) })
			sc.Step(`^the inbox has (\d+) open "([^"]*)" items? saying "([^"]*)"$`, func(n int, k, d string) error { return w.inboxSaying(n, k, d) })
			sc.Step(`^I ask "([^"]*)" to address the comments$`, func(id string) error { return w.address(id) })
			sc.Step(`^the session of "([^"]*)" shows "([^"]*)"$`, func(id, s string) error { return w.sessionShows(id, s) })
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"../../features/pr.feature"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
