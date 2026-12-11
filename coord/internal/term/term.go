// Package term bridges tmux sessions to the UI: each terminal is a `tmux attach-session`
// client running under a pty, streamed to the frontend as base64 chunks.
package term

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/creack/pty"
	"github.com/iszlai/tools/coord/internal/config"
)

// EmitFunc delivers an event to the frontend (runtime.EventsEmit bound to the app ctx in production).
type EmitFunc func(event string, data ...interface{})

// readyTimeout flushes buffered output even if the frontend never signals readiness.
const readyTimeout = time.Second

// Manager owns all open terminals.
type Manager struct {
	cfg  config.Config
	emit EmitFunc
	seq  atomic.Uint64

	mu    sync.Mutex
	terms map[string]*terminal
}

type terminal struct {
	id  string
	cmd *exec.Cmd
	pty *os.File

	// Output is buffered until the frontend has subscribed to term:data:<id>
	// (signalled by its first Resize/Write), so the initial tmux redraw isn't lost.
	mu      sync.Mutex
	ready   bool
	pending [][]byte
}

func NewManager(cfg config.Config, emit EmitFunc) *Manager {
	return &Manager{cfg: cfg, emit: emit, terms: map[string]*terminal{}}
}

// EnsureSession creates a detached tmux session running the default shell in dir, unless it already exists.
func (m *Manager) EnsureSession(name, dir string) error {
	if exec.Command(m.cfg.TmuxBin, m.cfg.TmuxArgs("has-session", "-t", "="+name)...).Run() == nil {
		return nil
	}
	out, err := exec.Command(m.cfg.TmuxBin, m.cfg.TmuxArgs("new-session", "-d", "-s", name, "-c", dir)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("tmux new-session %s: %v: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Open attaches a new tmux client to session under a pty of the given size.
func (m *Manager) Open(session string, cols, rows int) (string, error) {
	if session == "" {
		return "", fmt.Errorf("no tmux session")
	}
	// -u: the client is UTF-8 whatever the locale says, otherwise tmux shows Claude Code's symbols as "_".
	cmd := exec.Command(m.cfg.TmuxBin, append([]string{"-u"}, m.cfg.TmuxArgs("attach-session", "-t", session)...)...)
	cmd.Env = attachEnv()
	f, err := pty.StartWithSize(cmd, winsize(cols, rows))
	if err != nil {
		return "", fmt.Errorf("attach %s: %w", session, err)
	}
	t := &terminal{id: fmt.Sprintf("t%d", m.seq.Add(1)), cmd: cmd, pty: f}

	m.mu.Lock()
	m.terms[t.id] = t
	m.mu.Unlock()

	go m.pump(t)
	time.AfterFunc(readyTimeout, func() { m.markReady(t) })
	return t.id, nil
}

// Write sends base64-encoded input to the terminal.
func (m *Manager) Write(termID, dataBase64 string) error {
	t, err := m.get(termID)
	if err != nil {
		return err
	}
	m.markReady(t)
	b, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return fmt.Errorf("decode input: %w", err)
	}
	_, err = t.pty.Write(b)
	return err
}

// Resize changes the pty size; tmux follows via SIGWINCH.
func (m *Manager) Resize(termID string, cols, rows int) error {
	t, err := m.get(termID)
	if err != nil {
		return err
	}
	m.markReady(t)
	return pty.Setsize(t.pty, winsize(cols, rows))
}

// Close kills the attach client only. The tmux session (and claude in it) keeps running.
func (m *Manager) Close(termID string) error {
	m.mu.Lock()
	t, ok := m.terms[termID]
	delete(m.terms, termID)
	m.mu.Unlock()
	if !ok {
		return nil
	}
	if t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
	return t.pty.Close()
}

// CloseAll detaches every terminal (app shutdown).
func (m *Manager) CloseAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.terms))
	for id := range m.terms {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		_ = m.Close(id)
	}
}

func (m *Manager) get(termID string) (*terminal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.terms[termID]
	if !ok {
		return nil, fmt.Errorf("unknown terminal %q", termID)
	}
	return t, nil
}

func (m *Manager) pump(t *terminal) {
	buf := make([]byte, 32*1024)
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			m.deliver(t, append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			break
		}
	}
	_ = t.cmd.Wait()
	m.markReady(t) // flush anything still buffered before announcing exit
	m.mu.Lock()
	if m.terms[t.id] == t {
		delete(m.terms, t.id)
	}
	m.mu.Unlock()
	_ = t.pty.Close()
	m.emit("term:exit:" + t.id)
}

func (m *Manager) deliver(t *terminal, b []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ready {
		t.pending = append(t.pending, b)
		return
	}
	m.emit("term:data:"+t.id, base64.StdEncoding.EncodeToString(b))
}

func (m *Manager) markReady(t *terminal) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ready {
		return
	}
	t.ready = true
	for _, b := range t.pending {
		m.emit("term:data:"+t.id, base64.StdEncoding.EncodeToString(b))
	}
	t.pending = nil
}

func winsize(cols, rows int) *pty.Winsize {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	return &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}
}

// attachEnv is the app env with TERM set for xterm.js and TMUX removed, so attaching
// works even when coord itself was started from inside tmux.
func attachEnv() []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "TERM=") || strings.HasPrefix(kv, "TMUX=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "TERM=xterm-256color")
}
