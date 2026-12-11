package posts_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"github.com/iszlai/tools/coord/internal/cli"
	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/posts"
	"github.com/iszlai/tools/coord/internal/store"
)

// fakeTasks builds tasks from coord.db rows; the th title comes from the scenario.
type fakeTasks struct {
	st     *store.Store
	titles map[string]string
}

func (f *fakeTasks) Get(ctx context.Context, id string) (model.Task, error) {
	r, err := f.st.Get(ctx, id)
	if err != nil {
		return model.Task{}, err
	}
	return model.Task{
		ID: r.ID, Title: f.titles[r.ID], RepoPath: r.RepoPath, Repo: filepath.Base(r.RepoPath), Branch: r.Branch,
		Worktree: r.Worktree, PRURL: r.PRURL, PRNumber: r.PRNumber, LinearID: r.LinearID, LinearURL: r.LinearURL,
		DeployPRURL: r.DeployPRURL,
	}, nil
}

type world struct {
	t      *testing.T
	root   string
	ghDir  string
	cfg    config.Config
	st     *store.Store
	tasks  *fakeTasks
	svc    *posts.Service
	itemID int64
	code   int
	stderr string
	draft  posts.Draft
	err    error
}

func (w *world) setup(id, title string, pr int, url string) error {
	w.root = w.t.TempDir()
	data := filepath.Join(w.root, "data")
	repo := filepath.Join(w.root, "widgets")
	w.ghDir = filepath.Join(w.root, "gh")
	for _, d := range []string{data, repo, w.ghDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	fakeGh := filepath.Join(w.root, "gh.sh")
	script := fmt.Sprintf(`#!/bin/sh
d=%q
[ -e "$d/broken" ] && { echo "gh: not logged in" >&2; exit 4; }
case "$1 $2" in
"pr view") cat "$d/view.json" ;;
*) echo "unexpected: $*" >&2; exit 2 ;;
esac
`, w.ghDir)
	if err := os.WriteFile(fakeGh, []byte(script), 0o755); err != nil {
		return err
	}
	w.cfg = config.Config{DataDir: data, DBPath: filepath.Join(data, "coord.db"), GhBin: fakeGh, ReviewChannel: "#pr-reviews", DeployChannel: "#deploys"}
	st, err := store.Open(w.cfg.DBPath)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { st.Close() })
	w.st = st
	ctx := context.Background()
	if err := st.InsertTask(ctx, store.Row{ID: id, RepoPath: repo, Branch: "coord/" + id, Worktree: repo,
		TmuxSession: "coord-" + id, Stage: "pr-open", CreatedAt: "2026-12-11T00:00:00Z"}); err != nil {
		return err
	}
	if err := st.Update(ctx, id, map[string]any{"pr_url": url, "pr_number": pr}); err != nil {
		return err
	}
	w.tasks = &fakeTasks{st: st, titles: map[string]string{id: title}}
	w.svc = posts.New(st, w.tasks, w.cfg)
	return nil
}

func (w *world) ghPR(title, body string) error {
	body = strings.ReplaceAll(body, `\n`, "\n")
	return os.WriteFile(filepath.Join(w.ghDir, "view.json"),
		fmt.Appendf(nil, `{"title":%q,"body":%q}`, title, body), 0o644)
}

func (w *world) ghBroken() error { return os.WriteFile(filepath.Join(w.ghDir, "broken"), nil, 0o644) }

func (w *world) runSet(cmdline string) error {
	args := strings.Fields(cmdline)
	if len(args) < 2 || args[0] != "coord" || args[1] != "set" {
		return fmt.Errorf("not a coord set command: %q", cmdline)
	}
	var out, errb bytes.Buffer
	w.code = cli.Set(w.cfg, args[2:], &out, &errb)
	w.stderr = errb.String()
	return nil
}

func (w *world) ranSet(cmdline string) error {
	if err := w.runSet(cmdline); err != nil {
		return err
	}
	return w.succeeded()
}

func (w *world) succeeded() error {
	if w.code != 0 {
		return fmt.Errorf("exit %d: %s", w.code, w.stderr)
	}
	return nil
}

func (w *world) failed() error {
	if w.code == 0 {
		return fmt.Errorf("expected failure, got exit 0")
	}
	return nil
}

func (w *world) linear(id, wantID, wantURL string) error {
	r, err := w.st.Get(context.Background(), id)
	if err != nil {
		return err
	}
	if r.LinearID != wantID || r.LinearURL != wantURL {
		return fmt.Errorf("linear = %q %q, want %q %q", r.LinearID, r.LinearURL, wantID, wantURL)
	}
	return nil
}

func (w *world) eventExists(kind, id string) error {
	var n int
	if err := w.st.DB().QueryRow(`SELECT COUNT(*) FROM events WHERE task_id=? AND kind=?`, id, kind).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("no %q event for %s", kind, id)
	}
	return nil
}

func (w *world) deployPRs(id, urls string) error {
	return w.st.Update(context.Background(), id, map[string]any{"deploy_pr_url": urls})
}

func (w *world) postItem(key, id string) error {
	n, err := inbox.New(w.st.DB()).Add(context.Background(), id, inbox.NeedsPost, "post it", key)
	w.itemID = n
	return err
}

func (w *world) otherItem(kind, id string) error {
	n, err := inbox.New(w.st.DB()).Add(context.Background(), id, kind, "x", "")
	w.itemID = n
	return err
}

func (w *world) override(name, content string) error {
	p := filepath.Join(w.cfg.DataDir, "prompts", filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(content), 0o644)
}

func (w *world) doDraft() {
	w.draft, w.err = w.svc.Draft(context.Background(), w.itemID)
}

func (w *world) draftOK() error {
	if w.err != nil {
		return fmt.Errorf("draft failed: %v", w.err)
	}
	return nil
}

func (w *world) channel(want string) error {
	if err := w.draftOK(); err != nil {
		return err
	}
	if w.draft.Channel != want {
		return fmt.Errorf("channel %q, want %q", w.draft.Channel, want)
	}
	return nil
}

func (w *world) contains(s string) error {
	if err := w.draftOK(); err != nil {
		return err
	}
	if !strings.Contains(w.draft.Body, s) {
		return fmt.Errorf("draft lacks %q:\n%s", s, w.draft.Body)
	}
	return nil
}

func (w *world) lacks(s string) error {
	if err := w.draftOK(); err != nil {
		return err
	}
	if strings.Contains(w.draft.Body, s) {
		return fmt.Errorf("draft has %q:\n%s", s, w.draft.Body)
	}
	return nil
}

func (w *world) bodyIs(want string) error {
	if err := w.draftOK(); err != nil {
		return err
	}
	if w.draft.Body != want {
		return fmt.Errorf("body %q, want %q", w.draft.Body, want)
	}
	return nil
}

func (w *world) draftFailed() error {
	if w.err == nil {
		return fmt.Errorf("expected draft to fail, got %+v", w.draft)
	}
	return nil
}

func (w *world) markPosted(body string) error {
	return w.svc.MarkPosted(context.Background(), w.itemID, body)
}

func (w *world) resolved() error {
	var at string
	if err := w.st.DB().QueryRow(`SELECT resolved_at FROM inbox WHERE id=?`, w.itemID).Scan(&at); err != nil {
		return err
	}
	if at == "" {
		return fmt.Errorf("item %d still open", w.itemID)
	}
	return nil
}

func (w *world) postRecorded(channel, body, id string) error {
	var n int
	if err := w.st.DB().QueryRow(`SELECT COUNT(*) FROM posts WHERE task_id=? AND channel=? AND body=? AND posted_at<>''`,
		id, channel, body).Scan(&n); err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("%d matching posts, want 1", n)
	}
	return nil
}

func (w *world) markAgainFails() error {
	if err := w.svc.MarkPosted(context.Background(), w.itemID, "again"); err == nil {
		return fmt.Errorf("second MarkPosted succeeded")
	}
	return nil
}

func TestPosts(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &world{t: t}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*w = world{t: t}
				return ctx, nil
			})
			sc.Step(`^task "([^"]*)" titled "([^"]*)" with PR (\d+) at "([^"]*)"$`, w.setup)
			sc.Step(`^gh describes PRs with title "([^"]*)" and body "([^"]*)"$`, w.ghPR)
			sc.Step(`^gh is broken$`, w.ghBroken)
			sc.Step(`^the worker runs "([^"]*)"$`, w.runSet)
			sc.Step(`^the worker ran "([^"]*)"$`, w.ranSet)
			sc.Step(`^the command succeeds$`, w.succeeded)
			sc.Step(`^the command fails$`, w.failed)
			sc.Step(`^task "([^"]*)" has linear id "([^"]*)" and linear url "([^"]*)"$`, w.linear)
			sc.Step(`^a "([^"]*)" event exists for "([^"]*)"$`, w.eventExists)
			sc.Step(`^task "([^"]*)" has deploy PRs "([^"]*)"$`, w.deployPRs)
			sc.Step(`^a needs-post item "([^"]*)" for "([^"]*)"$`, w.postItem)
			sc.Step(`^a "([^"]*)" item for "([^"]*)"$`, w.otherItem)
			sc.Step(`^the prompt override "([^"]*)" is "([^"]*)"$`, w.override)
			sc.Step(`^I draft the post$`, w.doDraft)
			sc.Step(`^the draft channel is "([^"]*)"$`, w.channel)
			sc.Step(`^the draft contains "([^"]*)"$`, w.contains)
			sc.Step(`^the draft does not contain "([^"]*)"$`, w.lacks)
			sc.Step(`^the draft body is "([^"]*)"$`, w.bodyIs)
			sc.Step(`^drafting failed$`, w.draftFailed)
			sc.Step(`^I mark it posted with "([^"]*)"$`, w.markPosted)
			sc.Step(`^the item is resolved$`, w.resolved)
			sc.Step(`^a post to "([^"]*)" with body "([^"]*)" is recorded for "([^"]*)"$`, w.postRecorded)
			sc.Step(`^marking it posted again fails$`, w.markAgainFails)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"features/posts.feature"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
