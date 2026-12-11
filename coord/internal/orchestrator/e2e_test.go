package orchestrator_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/iszlai/tools/coord/internal/cli"
	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/orchestrator"
	"github.com/iszlai/tools/coord/internal/tasks"
)

type world struct {
	t       *testing.T
	root    string
	repo    string
	calls   string // fake claude writes one dir per start here: calls/<n>/{args,prompt,env,cwd,stdin}
	cfg     config.Config
	svc     *tasks.Service
	orch    *orchestrator.Service
	firstID string
	out     string
	code    int
}

func (w *world) sh(dir, name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}

func thBin() string {
	if p, err := exec.LookPath("th"); err == nil {
		return p
	}
	return "th"
}

func (w *world) setup() error {
	w.root = w.t.TempDir()
	data := filepath.Join(w.root, "data")
	w.repo = filepath.Join(w.root, "repo")
	w.calls = filepath.Join(w.root, "calls")
	for _, d := range []string{w.repo, w.calls} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	w.sh(w.repo, "git", "init", "-q", "-b", "main")
	w.sh(w.repo, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")
	fake := filepath.Join(w.root, "claude.sh")
	// Task workers (COORD_TASK set) just echo; only orchestrator starts are recorded.
	script := `#!/bin/sh
[ -n "$COORD_TASK" ] && exec cat
d="` + w.calls + `/$(ls "` + w.calls + `" | wc -l | tr -d ' ')x"
mkdir -p "$d"
pwd -P > "$d/cwd"
env > "$d/env"
printf '%s\n' "$@" > "$d/args"
for a in "$@"; do last="$a"; done
printf '%s' "$last" > "$d/prompt"
exec tee "$d/stdin"
`
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		return err
	}
	sock := fmt.Sprintf("coordorch-%d-%d", os.Getpid(), time.Now().UnixNano())
	w.cfg = config.Config{
		DataDir: data, WorktreeRoot: filepath.Join(data, "worktrees"), DBPath: filepath.Join(data, "coord.db"),
		ThBin: thBin(), TmuxBin: "tmux", TmuxSocket: sock, ClaudeCmd: []string{fake},
		VaultDir: filepath.Join(w.root, "no-vault"),
	}
	// The CLI loads its config from the environment. COORD_TASK is set to prove the orchestrator drops it.
	for k, v := range map[string]string{
		"COORD_DATA": data, "COORD_TH": w.cfg.ThBin, "COORD_TMUX": "tmux", "COORD_TMUX_SOCKET": sock,
		"COORD_CLAUDE": fake, "COORD_VAULT": w.cfg.VaultDir, "COORD_GH": "false", "COORD_TASK": "TH-99",
	} {
		w.t.Setenv(k, v)
	}
	w.t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	svc, err := tasks.New(w.cfg)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { svc.Close() })
	w.svc = svc
	w.orch = orchestrator.New(svc)
	orchestrator.GraceTimeout = 700 * time.Millisecond
	orchestrator.PollInterval = 100 * time.Millisecond
	return nil
}

// runs returns the fake claude's call dirs in start order, waiting briefly for want of them to appear.
func (w *world) runs(want int) []string {
	var dirs []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		dirs = dirs[:0]
		for i := 0; ; i++ {
			d := filepath.Join(w.calls, strconv.Itoa(i)+"x")
			if _, err := os.Stat(filepath.Join(d, "prompt")); err != nil {
				break
			}
			dirs = append(dirs, d)
		}
		if len(dirs) >= want {
			break
		}
	}
	return dirs
}

func (w *world) read(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return string(b)
}

func (w *world) start() error {
	st, err := w.orch.Start(context.Background())
	if w.firstID == "" {
		w.firstID = st.ClaudeSessionID
	}
	w.runs(1) // the pane's process starts asynchronously; let it record before later steps kill it
	return err
}

func (w *world) respawn(kind string) error {
	_, err := w.orch.Respawn(context.Background(), kind == "graceful")
	return err
}

func (w *world) live() error {
	st, err := w.orch.Status(context.Background())
	if err != nil {
		return err
	}
	if !st.Live || st.Session != "coord-orchestrator" {
		return fmt.Errorf("orchestrator not live: %+v", st)
	}
	return nil
}

func (w *world) startedN(n int) error {
	if got := len(w.runs(n)); got != n {
		return fmt.Errorf("claude started %d times, want %d", got, n)
	}
	time.Sleep(300 * time.Millisecond) // an unexpected extra start would show up by now
	if got := len(w.runs(n)); got != n {
		return fmt.Errorf("claude started %d times, want %d", got, n)
	}
	return nil
}

func (w *world) latest() (string, error) {
	r := w.runs(1)
	if len(r) == 0 {
		return "", fmt.Errorf("claude never started")
	}
	return r[len(r)-1], nil
}

func (w *world) ranInDataDir() error {
	d, err := w.latest()
	if err != nil {
		return err
	}
	want, _ := filepath.EvalSymlinks(w.cfg.DataDir)
	if got := strings.TrimSpace(w.read(d, "cwd")); got != want {
		return fmt.Errorf("claude cwd = %q, want %q", got, want)
	}
	return nil
}

func (w *world) envData() error {
	d, err := w.latest()
	if err != nil {
		return err
	}
	if line := "COORD_DATA=" + w.cfg.DataDir; !strings.Contains("\n"+w.read(d, "env"), "\n"+line+"\n") {
		return fmt.Errorf("env lacks %s:\n%s", line, w.read(d, "env"))
	}
	return nil
}

func (w *world) envNoTask() error {
	d, err := w.latest()
	if err != nil {
		return err
	}
	if strings.Contains("\n"+w.read(d, "env"), "\nCOORD_TASK=") {
		return fmt.Errorf("env has COORD_TASK:\n%s", w.read(d, "env"))
	}
	return nil
}

func (w *world) promptContains(sub string) error {
	d, err := w.latest()
	if err != nil {
		return err
	}
	if p := w.read(d, "prompt"); !strings.Contains(p, sub) {
		return fmt.Errorf("prompt lacks %q:\n%s", sub, p)
	}
	return nil
}

func (w *world) idChanged() error {
	st, err := w.orch.Status(context.Background())
	if err != nil {
		return err
	}
	if st.ClaudeSessionID == "" || st.ClaudeSessionID == w.firstID {
		return fmt.Errorf("claude session id %q did not change from %q", st.ClaudeSessionID, w.firstID)
	}
	d, err := w.latest()
	if err != nil {
		return err
	}
	if !strings.Contains(w.read(d, "args"), st.ClaudeSessionID) {
		return fmt.Errorf("latest claude args lack session id %s", st.ClaudeSessionID)
	}
	return nil
}

func (w *world) handoffSays(text string) error {
	return os.WriteFile(w.orch.HandoffPath(), []byte("# Orchestrator handoff\n\n"+text+"\n"), 0o644)
}

func (w *world) askedForHandoff() error {
	r := w.runs(2)
	if len(r) < 2 {
		return fmt.Errorf("claude started %d times", len(r))
	}
	if s := w.read(r[0], "stdin"); !strings.Contains(s, "Update "+w.orch.HandoffPath()) {
		return fmt.Errorf("first run was not asked to update its handoff; it got:\n%s", s)
	}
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

func (w *world) inboxItem(kind, id, detail string) error {
	_, err := inbox.New(w.svc.Store().DB()).Add(context.Background(), id, kind, detail, "")
	return err
}

func (w *world) logEntry(title string) error {
	entry := "## 2026-12-11 — " + title + "\n\nWhy we did it.\n"
	return os.WriteFile(filepath.Join(w.cfg.DataDir, "captains-log.md"), []byte(entry), 0o644)
}

// coord runs the real CLI entry point and captures its stdout.
func (w *world) coord(args ...string) error {
	r, wr, err := os.Pipe()
	if err != nil {
		return err
	}
	old := os.Stdout
	os.Stdout = wr
	done := make(chan string)
	go func() {
		var b bytes.Buffer
		_, _ = io.Copy(&b, r)
		done <- b.String()
	}()
	w.code = cli.Main(append([]string{"coord"}, args...))
	os.Stdout = old
	wr.Close()
	w.out = <-done
	return nil
}

func (w *world) runBrief(cmd string) error { return w.coord(cmd) }

func (w *world) runNew(title, prompt string) error {
	return w.coord("new", title, "-d", prompt, "--repo", w.repo)
}

func (w *world) succeeded() error {
	if w.code != 0 {
		return fmt.Errorf("exit code %d, output:\n%s", w.code, w.out)
	}
	return nil
}

func (w *world) outContains(sub string) error {
	if !strings.Contains(w.out, sub) {
		return fmt.Errorf("output lacks %q:\n%s", sub, w.out)
	}
	return nil
}

func (w *world) outIs(want string) error {
	if got := strings.TrimSpace(w.out); got != want {
		return fmt.Errorf("output = %q, want %q", got, want)
	}
	return nil
}

func (w *world) shorterThan(n int) error {
	if got := strings.Count(w.out, "\n"); got >= n {
		return fmt.Errorf("output has %d lines, want < %d:\n%s", got, n, w.out)
	}
	return nil
}

func (w *world) taskReady(id, title string) error {
	t, err := w.svc.Get(context.Background(), id)
	if err != nil {
		return err
	}
	if t.Title != title || !t.SessionLive {
		return fmt.Errorf("task %+v: want title %q and a live session", t, title)
	}
	if st, err := os.Stat(t.Worktree); err != nil || !st.IsDir() {
		return fmt.Errorf("worktree %s missing", t.Worktree)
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
			sc.Step(`^a data dir, a repo and a fake claude that records how it was started$`, func() error { return w.setup() })
			sc.Step(`^I start the orchestrator$`, w.start)
			sc.Step(`^I respawn the orchestrator "(hard|graceful)"$`, w.respawn)
			sc.Step(`^the orchestrator session is live$`, w.live)
			sc.Step(`^claude was started (\d+) times?$`, w.startedN)
			sc.Step(`^claude ran in the data dir$`, w.ranInDataDir)
			sc.Step(`^claude's env has COORD_DATA set to the data dir$`, w.envData)
			sc.Step(`^claude's env has no COORD_TASK$`, w.envNoTask)
			sc.Step(`^the latest claude prompt contains "((?:[^"\\]|\\.)*)"$`, func(s string) error {
				return w.promptContains(strings.ReplaceAll(s, `\"`, `"`))
			})
			sc.Step(`^the claude session id changed$`, w.idChanged)
			sc.Step(`^the orchestrator handoff says "([^"]*)"$`, w.handoffSays)
			sc.Step(`^claude's first run was asked to update its handoff$`, w.askedForHandoff)
			sc.Step(`^a task "([^"]*)" titled "([^"]*)"$`, w.task)
			sc.Step(`^the inbox has a "([^"]*)" item for "([^"]*)" saying "([^"]*)"$`, w.inboxItem)
			sc.Step(`^the captain's log has an entry "([^"]*)"$`, w.logEntry)
			sc.Step(`^I run coord "([^"]*)"$`, w.runBrief)
			sc.Step(`^I run coord new "([^"]*)" with prompt "([^"]*)" in the repo$`, w.runNew)
			sc.Step(`^the command succeeded$`, w.succeeded)
			sc.Step(`^the output contains "((?:[^"\\]|\\.)*)"$`, func(s string) error {
				return w.outContains(strings.ReplaceAll(s, `\"`, `"`))
			})
			sc.Step(`^the output is "([^"]*)"$`, w.outIs)
			sc.Step(`^the output is shorter than (\d+) lines$`, w.shorterThan)
			sc.Step(`^task "([^"]*)" is titled "([^"]*)" with a worktree and a live session$`, w.taskReady)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"features"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
