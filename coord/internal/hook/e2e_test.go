package hook_test

import (
	"bytes"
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

	"github.com/iszlai/tools/coord/internal/cli"
	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/hook"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/store"
)

// TestMain lets the test binary double as the coord CLI so the hook can run as a real subprocess.
func TestMain(m *testing.M) {
	if os.Getenv("COORD_TEST_AS_CLI") == "1" {
		os.Exit(cli.Main([]string{"coord", "hook"}))
	}
	os.Exit(m.Run())
}

type world struct {
	t          *testing.T
	dir        string
	cfg        config.Config
	st         *store.Store
	ib         *inbox.Inbox
	transcript string
	settings   []byte
	settingsAt string
	bin        string
	exit       int
	askErr     error
}

func (w *world) setup(task string) error {
	w.dir = filepath.Join(w.t.TempDir(), "data dir")
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		return err
	}
	w.cfg = config.Config{DataDir: w.dir, DBPath: filepath.Join(w.dir, "coord.db")}
	st, err := store.Open(w.cfg.DBPath)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { st.Close() })
	w.st = st
	w.ib = inbox.New(st.DB())
	return st.InsertTask(context.Background(), store.Row{ID: task, RepoPath: "/r", Branch: "b", Worktree: "/w", TmuxSession: "coord-" + task, Stage: "working", CreatedAt: time.Now().UTC().Format(time.RFC3339)})
}

func payload(event, msg, transcript string) []byte {
	b, _ := json.Marshal(map[string]any{"hook_event_name": event, "session_id": "s1", "transcript_path": transcript, "message": msg})
	return b
}

func (w *world) hookEvent(event, msg string) error {
	hook.Run(w.cfg.DBPath, w.dir, "TH-1", bytes.NewReader(payload(event, msg, w.transcript)))
	return nil
}

func (w *world) hookRaw(fields map[string]any) error {
	fields["session_id"] = "s1"
	fields["transcript_path"] = w.transcript
	b, _ := json.Marshal(fields)
	hook.Run(w.cfg.DBPath, w.dir, "TH-1", bytes.NewReader(b))
	return nil
}

func (w *world) stopWith(last string) error {
	return w.hookRaw(map[string]any{"hook_event_name": "Stop", "last_assistant_message": last})
}

func (w *world) promptWith(prompt string) error {
	return w.hookRaw(map[string]any{"hook_event_name": "UserPromptSubmit", "prompt": prompt})
}

func (w *world) asks(kind, text string) error {
	w.askErr = hook.RecordAsk(context.Background(), w.st, "TH-1", kind, text)
	if kind != "please" && w.askErr != nil {
		return w.askErr
	}
	return nil
}

func (w *world) askFailed() error {
	if w.askErr == nil {
		return fmt.Errorf("ask was accepted")
	}
	return nil
}

func (w *world) repoOrigin(url string) error {
	repo := filepath.Join(w.t.TempDir(), "repo")
	for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "remote", "add", "origin", url}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %v: %v %s", args, err, out)
		}
	}
	_, err := w.st.DB().Exec(`UPDATE tasks SET worktree=? WHERE id='TH-1'`, repo)
	return err
}

func (w *world) linkedPRs(task, want string) error {
	prs, err := w.st.TaskPRs(context.Background(), task)
	if err != nil {
		return err
	}
	var got []string
	for _, p := range prs {
		got = append(got, p.URL)
	}
	if strings.Join(got, ", ") != want {
		return fmt.Errorf("linked PRs %q, want %q", strings.Join(got, ", "), want)
	}
	return nil
}

func (w *world) genSettings() error {
	w.bin = filepath.Join(w.t.TempDir(), "my apps", "coord's bin")
	w.settingsAt = filepath.Join(w.dir, hook.SettingsFile)
	changed, err := hook.WriteSettings(w.settingsAt, w.bin)
	if err != nil || !changed {
		return fmt.Errorf("write: changed=%v err=%v", changed, err)
	}
	w.settings, err = os.ReadFile(w.settingsAt)
	return err
}

type cfgShape struct {
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
			Timeout int    `json:"timeout"`
		} `json:"hooks"`
	} `json:"hooks"`
}

func (w *world) parse() (cfgShape, error) {
	var c cfgShape
	return c, json.Unmarshal(w.settings, &c)
}

func (w *world) settingsValid() error {
	c, err := w.parse()
	if err != nil {
		return err
	}
	for _, e := range []string{"UserPromptSubmit", "PreToolUse", "Notification", "Stop", "PreCompact"} {
		if len(c.Hooks[e]) == 0 || len(c.Hooks[e][0].Hooks) == 0 || c.Hooks[e][0].Hooks[0].Type != "command" {
			return fmt.Errorf("missing hook %s", e)
		}
	}
	return nil
}

func (w *world) commandsQuoted() error {
	c, _ := w.parse()
	q := "'" + strings.ReplaceAll(w.bin, "'", `'\''`) + "'"
	for e, gs := range c.Hooks {
		for _, g := range gs {
			for _, h := range g.Hooks {
				if !strings.HasPrefix(h.Command, q+" ") || !filepath.IsAbs(w.bin) {
					return fmt.Errorf("%s: command %q does not start with %s", e, h.Command, q)
				}
			}
		}
	}
	return nil
}

func (w *world) handoffEntries() error {
	c, _ := w.parse()
	has := func(event, suffix string) bool {
		for _, g := range c.Hooks[event] {
			for _, h := range g.Hooks {
				if strings.HasSuffix(h.Command, " "+suffix) {
					return true
				}
			}
		}
		return false
	}
	if !has("Stop", "handoff-check") || !has("PreCompact", "handoff-check --precompact") {
		return fmt.Errorf("handoff-check entries missing: %s", w.settings)
	}
	return nil
}

func (w *world) rewriteNoop() error {
	old, _ := os.Stat(w.settingsAt)
	time.Sleep(20 * time.Millisecond)
	changed, err := hook.WriteSettings(w.settingsAt, w.bin)
	if err != nil {
		return err
	}
	now, _ := os.Stat(w.settingsAt)
	if changed || !now.ModTime().Equal(old.ModTime()) {
		return fmt.Errorf("file was rewritten")
	}
	return nil
}

func (w *world) taskState(id, want string) error {
	r, err := w.st.Get(context.Background(), id)
	if err != nil {
		return err
	}
	if r.State != want || r.StateAt == "" {
		return fmt.Errorf("state=%q at=%q, want %q", r.State, r.StateAt, want)
	}
	return nil
}

func (w *world) openItems(n int, task, kind, detail string) error {
	items, err := w.ib.Open(context.Background())
	if err != nil {
		return err
	}
	if len(items) != n {
		return fmt.Errorf("%d open items, want %d: %+v", len(items), n, items)
	}
	if n == 1 && (items[0].TaskID != task || items[0].Kind != kind || items[0].Detail != detail) {
		return fmt.Errorf("item = %+v", items[0])
	}
	return nil
}

func (w *world) noItems(n int) error { return w.openItems(n, "", "", "") }

func (w *world) transcriptWith(text string) error {
	w.transcript = filepath.Join(w.dir, "t.jsonl")
	lines := []string{
		`{"type":"user","message":{"role":"user","content":"do it"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"early text"}]}}`,
	}
	b, _ := json.Marshal(text)
	lines = append(lines,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":`+string(b)+`}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{}}]}}`,
		`not json`)
	return os.WriteFile(w.transcript, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func (w *world) eventLogged(task, kind string) error {
	var n int
	if err := w.st.DB().QueryRow(`SELECT COUNT(*) FROM events WHERE task_id=? AND kind=?`, task, kind).Scan(&n); err != nil || n == 0 {
		return fmt.Errorf("event %s not found (n=%d err=%v)", kind, n, err)
	}
	return nil
}

func (w *world) dismiss() error {
	items, err := w.ib.Open(context.Background())
	if err != nil || len(items) == 0 {
		return fmt.Errorf("nothing to dismiss: %v", err)
	}
	return w.ib.Resolve(context.Background(), items[0].ID)
}

func (w *world) subprocess(task string, stdin []byte) error {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "COORD_TEST_AS_CLI=1", "COORD_DATA="+w.dir)
	if task != "" {
		cmd.Env = append(cmd.Env, "COORD_TASK="+task)
	}
	cmd.Stdin = bytes.NewReader(stdin)
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- cmd.Run() }()
	select {
	case err := <-done:
		w.exit = 0
		if ee, ok := err.(*exec.ExitError); ok {
			w.exit = ee.ExitCode()
		} else if err != nil {
			return err
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		return fmt.Errorf("hook timed out")
	}
	if d := time.Since(start); d > 2*time.Second {
		return fmt.Errorf("hook took %v", d)
	}
	return nil
}

func (w *world) subNoTask() error { return w.subprocess("", payload("Notification", "x", "")) }
func (w *world) subTask(msg string) error {
	return w.subprocess("TH-1", payload("Notification", msg, ""))
}
func (w *world) subGarbage() error { return w.subprocess("TH-1", []byte("{{{ not json")) }
func (w *world) exited0() error {
	if w.exit != 0 {
		return fmt.Errorf("exit %d", w.exit)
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
			sc.Step(`^a fresh coord data dir with a task "([^"]*)"$`, w.setup)
			sc.Step(`^I generate the hook settings for a binary in a path with spaces$`, w.genSettings)
			sc.Step(`^the settings are valid JSON with hooks for UserPromptSubmit, PreToolUse, Notification, Stop and PreCompact$`, w.settingsValid)
			sc.Step(`^every hook command starts with the quoted absolute binary path$`, w.commandsQuoted)
			sc.Step(`^Stop also runs handoff-check and PreCompact runs handoff-check with --precompact$`, w.handoffEntries)
			sc.Step(`^rewriting the unchanged settings does not touch the file$`, w.rewriteNoop)
			sc.Step(`^(?:the hook receives|the hook received) a "([^"]*)" event with message "([^"]*)"$`, w.hookEvent)
			sc.Step(`^task "([^"]*)" has state "([^"]*)"$`, w.taskState)
			sc.Step(`^the hook receives a "Stop" event with last message "([^"]*)"$`, w.stopWith)
			sc.Step(`^the hook receives a "UserPromptSubmit" event with prompt "([^"]*)"$`, w.promptWith)
			sc.Step(`^the worker asks "([^"]*)" "([^"]*)"$`, w.asks)
			sc.Step(`^the ask failed$`, w.askFailed)
			sc.Step(`^the task's repo has origin "([^"]*)"$`, w.repoOrigin)
			sc.Step(`^task "([^"]*)" has linked PRs "([^"]*)"$`, w.linkedPRs)
			sc.Step(`^there is (1) open inbox items? for "([^"]*)" of kind "([^"]*)" with detail "([^"]*)"$`, func(n int, task, kind, detail string) error {
				return w.openItems(n, task, kind, detail)
			})
			sc.Step(`^there (?:are|is) (\d+) open inbox items?$`, w.noItems)
			sc.Step(`^a transcript whose last assistant message is "([^"]*)"$`, w.transcriptWith)
			sc.Step(`^the event log for "([^"]*)" contains "([^"]*)"$`, w.eventLogged)
			sc.Step(`^I dismiss the open inbox item$`, w.dismiss)
			sc.Step(`^the hook command runs as a subprocess without COORD_TASK and a "Notification" payload$`, w.subNoTask)
			sc.Step(`^the hook command runs as a subprocess for "TH-1" with a "Notification" payload "([^"]*)"$`, w.subTask)
			sc.Step(`^the hook command runs as a subprocess for "TH-1" with garbage on stdin$`, w.subGarbage)
			sc.Step(`^the process exits 0$`, w.exited0)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"../../features/inbox.feature"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
