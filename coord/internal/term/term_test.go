package term

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszlai/tools/coord/internal/config"
)

// recorder collects emitted events.
type recorder struct {
	mu     sync.Mutex
	output strings.Builder
	exited map[string]bool
}

func (r *recorder) emit(event string, data ...interface{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case strings.HasPrefix(event, "term:data:"):
		b, err := base64.StdEncoding.DecodeString(data[0].(string))
		if err == nil {
			r.output.Write(b)
		}
	case strings.HasPrefix(event, "term:exit:"):
		r.exited[strings.TrimPrefix(event, "term:exit:")] = true
	}
}

func (r *recorder) contains(s string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Contains(r.output.String(), s)
}

func (r *recorder) didExit(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exited[id]
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// privateTmux starts a tmux server on a private socket (never the user's default server)
// with one detached session running sh, and kills that server on cleanup.
func privateTmux(t *testing.T) (config.Config, string) {
	t.Helper()
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux not installed")
	}
	cfg := config.Config{TmuxBin: tmux, TmuxSocket: fmt.Sprintf("coord-term-test-%d-%d", os.Getpid(), time.Now().UnixNano())}
	run := func(args ...string) error {
		return exec.Command(tmux, append([]string{"-f", "/dev/null"}, cfg.TmuxArgs(args...)...)...).Run()
	}
	session := "coord-test"
	if err := run("new-session", "-d", "-s", session, "-x", "80", "-y", "24", "env", "PS1=$ ", "sh"); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	t.Cleanup(func() { _ = run("kill-server") })
	return cfg, session
}

func TestOpenWriteResizeClose(t *testing.T) {
	cfg, session := privateTmux(t)
	rec := &recorder{exited: map[string]bool{}}
	m := NewManager(cfg, rec.emit)
	defer m.CloseAll()

	id, err := m.Open(session, 100, 30)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := m.Resize(id, 120, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	waitFor(t, "client resize", func() bool {
		out, _ := exec.Command(cfg.TmuxBin, cfg.TmuxArgs("list-clients", "-t", session, "-F", "#{client_width}x#{client_height}")...).Output()
		return strings.TrimSpace(string(out)) == "120x40"
	})

	if err := m.Write(id, base64.StdEncoding.EncodeToString([]byte("echo hello-coord\r"))); err != nil {
		t.Fatalf("Write: %v", err)
	}
	waitFor(t, "hello-coord output", func() bool { return rec.contains("hello-coord") })

	if err := m.Close(id); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitFor(t, "exit event", func() bool { return rec.didExit(id) })
	if err := exec.Command(cfg.TmuxBin, cfg.TmuxArgs("has-session", "-t", session)...).Run(); err != nil {
		t.Fatalf("tmux session gone after Close: %v", err)
	}
	if err := m.Write(id, "eA=="); err == nil {
		t.Fatal("Write after Close should fail")
	}
}

func TestOpenMissingSessionExits(t *testing.T) {
	cfg, _ := privateTmux(t)
	rec := &recorder{exited: map[string]bool{}}
	m := NewManager(cfg, rec.emit)
	id, err := m.Open("does-not-exist", 80, 24)
	if err != nil {
		return // also acceptable
	}
	waitFor(t, "exit event", func() bool { return rec.didExit(id) })
}

func TestEnsureSession(t *testing.T) {
	cfg, _ := privateTmux(t)
	rec := &recorder{exited: map[string]bool{}}
	m := NewManager(cfg, rec.emit)
	defer m.CloseAll()
	dir := t.TempDir()

	if err := m.EnsureSession("coord-shell", dir); err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	created := func() string {
		out, err := exec.Command(cfg.TmuxBin, cfg.TmuxArgs("display-message", "-p", "-t", "=coord-shell:", "#{session_created} #{pane_current_path}")...).Output()
		if err != nil {
			t.Fatalf("display-message: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	first := created()
	if !strings.HasSuffix(first, dir) && !strings.HasSuffix(first, "/private"+dir) {
		t.Fatalf("shell not started in %s: %q", dir, first)
	}
	if err := m.EnsureSession("coord-shell", dir); err != nil {
		t.Fatalf("second EnsureSession: %v", err)
	}
	if again := created(); again != first {
		t.Fatalf("second EnsureSession replaced the session: %q -> %q", first, again)
	}

	id, err := m.Open("coord-shell", 80, 24)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := m.Write(id, base64.StdEncoding.EncodeToString([]byte("echo shell-ok\r"))); err != nil {
		t.Fatalf("Write: %v", err)
	}
	waitFor(t, "shell output", func() bool { return rec.contains("shell-ok") })
}

// Apps started from Finder have no locale; tmux must still send Claude Code's symbols, not "_".
func TestOpenSendsUTF8WithoutLocale(t *testing.T) {
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		t.Setenv(k, "")
	}
	cfg, session := privateTmux(t)
	rec := &recorder{exited: map[string]bool{}}
	m := NewManager(cfg, rec.emit)
	defer m.CloseAll()
	id, err := m.Open(session, 80, 24)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	// U+23FA, typed as octal escapes so the input itself is ASCII.
	if err := m.Write(id, base64.StdEncoding.EncodeToString([]byte(`printf 'x\342\217\272y\n'`+"\r"))); err != nil {
		t.Fatalf("Write: %v", err)
	}
	waitFor(t, "UTF-8 symbol in output", func() bool { return rec.contains("x⏺y") })
}

// tmux copy mode hands the selection to the terminal as OSC 52; the UI writes it to the clipboard.
func TestTmuxCopySendsOSC52(t *testing.T) {
	cfg, session := privateTmux(t)
	rec := &recorder{exited: map[string]bool{}}
	m := NewManager(cfg, rec.emit)
	defer m.CloseAll()
	if _, err := m.Open(session, 80, 24); err != nil {
		t.Fatalf("Open: %v", err)
	}
	waitFor(t, "client attached", func() bool {
		out, _ := exec.Command(cfg.TmuxBin, cfg.TmuxArgs("list-clients", "-t", session)...).Output()
		return len(out) > 0
	})
	if out, err := exec.Command(cfg.TmuxBin, cfg.TmuxArgs("set-buffer", "-w", "copied-text")...).CombinedOutput(); err != nil {
		t.Fatalf("set-buffer: %v %s", err, out)
	}
	// tmux leaves the selection field empty: ESC ] 52 ; ; <base64> BEL
	want := "\x1b]52;;" + base64.StdEncoding.EncodeToString([]byte("copied-text"))
	waitFor(t, "OSC 52 with the copied text", func() bool { return rec.contains(want) })
}
