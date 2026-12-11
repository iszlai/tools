package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/iszlai/tools/coord/internal/cli"
	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/store"
)

type hworld struct {
	t          *testing.T
	cfg        config.Config
	task       string
	handoff    string
	transcript string
	mtime      time.Time
	now        time.Time
	out        string
}

func (w *hworld) setup(task string, ago int) error {
	dir := w.t.TempDir()
	w.cfg = config.Config{DataDir: dir, DBPath: filepath.Join(dir, "coord.db")}
	w.task = task
	taskDir := filepath.Join(dir, "tasks", task)
	if err := os.MkdirAll(taskDir, 0o755); err != nil {
		return err
	}
	w.handoff = filepath.Join(taskDir, "handoff.md")
	if err := os.WriteFile(w.handoff, []byte("# handoff"), 0o644); err != nil {
		return err
	}
	w.now = time.Now()
	w.transcript = filepath.Join(dir, "transcript.jsonl")
	return w.touch(ago)
}

func (w *hworld) touch(minutesAgo int) error {
	w.mtime = w.now.Add(-time.Duration(minutesAgo) * time.Minute)
	return os.Chtimes(w.handoff, w.mtime, w.mtime)
}

func (w *hworld) writeTranscript(tool string, at time.Time) error {
	line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"x"},{"type":"tool_use","name":%q,"input":{}}]}}`+"\n",
		at.UTC().Format("2006-01-02T15:04:05.000Z"), tool)
	return os.WriteFile(w.transcript, []byte(`{"type":"user","message":{"content":"hi"}}`+"\n"+line), 0o644)
}

func (w *hworld) run(active, noTask, precompact bool, later time.Duration) {
	in, _ := json.Marshal(map[string]any{"transcript_path": w.transcript, "stop_hook_active": active, "hook_event_name": "Stop"})
	var out bytes.Buffer
	task := w.task
	if noTask {
		task = ""
	}
	if code := cli.HandoffCheck(w.cfg, bytes.NewReader(in), &out, task, precompact, w.now.Add(later)); code != 0 {
		w.t.Fatalf("exit code %d", code)
	}
	w.out = strings.TrimSpace(out.String())
}

func (w *hworld) noOutput() error {
	if w.out != "" {
		return fmt.Errorf("unexpected output %q", w.out)
	}
	return nil
}

func (w *hworld) blocked() error {
	var d struct{ Decision, Reason string }
	if err := json.Unmarshal([]byte(w.out), &d); err != nil {
		return fmt.Errorf("output %q: %v", w.out, err)
	}
	if d.Decision != "block" || !strings.Contains(d.Reason, w.handoff) {
		return fmt.Errorf("got %+v, want block mentioning %s", d, w.handoff)
	}
	return nil
}

func (w *hworld) precompactEvent(kind, task string) error {
	st, err := store.Open(w.cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	var n int
	if err := st.DB().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM events WHERE task_id=? AND kind=?`, task, kind).Scan(&n); err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("%d %q events for %s, want 1", n, kind, task)
	}
	return nil
}

func TestHandoffCheck(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &hworld{t: t}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*w = hworld{t: t}
				return ctx, nil
			})
			sc.Step(`^a coord data dir with task "([^"]*)" whose handoff.md was last touched (\d+) minutes ago$`, w.setup)
			sc.Step(`^the handoff was touched (\d+) minutes? ago$`, w.touch)
			sc.Step(`^the transcript shows an Edit tool call after the handoff mtime$`, func() error {
				return w.writeTranscript("Edit", w.mtime.Add(5*time.Minute))
			})
			sc.Step(`^the transcript shows an Edit tool call before the handoff mtime$`, func() error {
				return w.writeTranscript("Edit", w.mtime.Add(-5*time.Minute))
			})
			sc.Step(`^the transcript shows only a Read tool call$`, func() error {
				return w.writeTranscript("Read", w.mtime.Add(5*time.Minute))
			})
			sc.Step(`^the Stop hook runs$`, func() { w.run(false, false, false, 0) })
			sc.Step(`^the Stop hook runs with stop_hook_active$`, func() { w.run(true, false, false, 0) })
			sc.Step(`^the Stop hook runs without COORD_TASK$`, func() { w.run(false, true, false, 0) })
			sc.Step(`^the Stop hook runs (\d+) minutes later$`, func(n int) { w.run(false, false, false, time.Duration(n)*time.Minute) })
			sc.Step(`^the PreCompact hook runs$`, func() { w.run(false, false, true, 0) })
			sc.Step(`^there is no output$`, w.noOutput)
			sc.Step(`^the output is a block decision mentioning the handoff path$`, w.blocked)
			sc.Step(`^a "([^"]*)" event exists for "([^"]*)"$`, w.precompactEvent)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"features/handoff_check.feature"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
