// Package orchestrator runs the pinned claude session the user talks to (tmux session coord-orchestrator,
// cwd = the data dir). It belongs to no task: no th id, no COORD_TASK, no hooks.
package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/prompts"
	"github.com/iszlai/tools/coord/internal/tasks"
)

// Session is the orchestrator's tmux session name.
const Session = "coord-orchestrator"

// Graceful respawn tuning. Variables so tests can shorten them.
var (
	// GraceTimeout is how long a graceful respawn waits for handoff.md to be rewritten.
	GraceTimeout = 3 * time.Minute
	// PollInterval is how often handoff.md is checked while waiting.
	PollInterval = time.Second
	// Settle is how long to wait after handoff.md changed, so the agent can finish writing it.
	Settle = 3 * time.Second
)

// Status is what the UI shows in the orchestrator header.
type Status struct {
	Session         string `json:"session"`
	Live            bool   `json:"live"`
	DataDir         string `json:"dataDir"`
	HandoffPath     string `json:"handoffPath"`
	ClaudeSessionID string `json:"claudeSessionId"`
	StartedAt       string `json:"startedAt"` // RFC3339, last start or respawn
}

// state is persisted in <DataDir>/orchestrator/state.json.
type state struct {
	ClaudeSessionID string `json:"claude_session_id"`
	StartedAt       string `json:"started_at"`
}

// Service starts, inspects and respawns the orchestrator.
type Service struct{ svc *tasks.Service }

func New(svc *tasks.Service) *Service { return &Service{svc: svc} }

func (s *Service) dir() string { return filepath.Join(s.svc.Config().DataDir, "orchestrator") }

// HandoffPath is the orchestrator's own handoff file.
func (s *Service) HandoffPath() string { return filepath.Join(s.dir(), "handoff.md") }

func (s *Service) statePath() string { return filepath.Join(s.dir(), "state.json") }

func (s *Service) readState() state {
	var st state
	if b, err := os.ReadFile(s.statePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

// Status reports whether the session is live and what it was last started with.
func (s *Service) Status(ctx context.Context) (Status, error) {
	st := s.readState()
	return Status{
		Session: Session, Live: s.svc.SessionLive(ctx, Session), DataDir: s.svc.Config().DataDir,
		HandoffPath: s.HandoffPath(), ClaudeSessionID: st.ClaudeSessionID, StartedAt: st.StartedAt,
	}, nil
}

// Start launches the orchestrator if its session is not live; otherwise it does nothing.
func (s *Service) Start(ctx context.Context) (Status, error) {
	if s.svc.SessionLive(ctx, Session) {
		return s.Status(ctx)
	}
	return s.launch(ctx, false)
}

// Respawn restarts claude in the same tmux session name with a fresh context. If graceful and the session
// is live, the old agent is first asked to update its handoff, and the call waits for handoff.md to change
// (up to GraceTimeout).
func (s *Service) Respawn(ctx context.Context, graceful bool) (Status, error) {
	if graceful && s.svc.SessionLive(ctx, Session) {
		if err := s.askForHandoff(ctx); err != nil {
			return Status{}, fmt.Errorf("respawn orchestrator: %w", err)
		}
	}
	s.svc.KillSession(ctx, Session)
	return s.launch(ctx, true)
}

func (s *Service) askForHandoff(ctx context.Context) error {
	before := modTime(s.HandoffPath())
	msg := fmt.Sprintf("coord: you are about to be restarted with a fresh context. Update %s now so a new session can continue from it (user's goals, open threads, which tasks serve what, decisions, next steps), then stop.", s.HandoffPath())
	if err := s.svc.TypeInto(ctx, Session, msg); err != nil {
		return err
	}
	deadline := time.Now().Add(GraceTimeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(PollInterval):
		}
		if modTime(s.HandoffPath()).After(before) {
			time.Sleep(Settle)
			return nil
		}
	}
	return nil // timed out: respawn anyway from the last saved handoff
}

func modTime(path string) time.Time {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

func (s *Service) launch(ctx context.Context, respawn bool) (Status, error) {
	if err := os.MkdirAll(s.dir(), 0o755); err != nil {
		return Status{}, err
	}
	if _, err := os.Stat(s.HandoffPath()); errors.Is(err, os.ErrNotExist) {
		skel := "# Orchestrator handoff\n\n## User's goals\n\n(none yet)\n\n## Open threads\n\n(none yet)\n\n## Decisions\n\n(none yet)\n\n## Next steps\n\n(none yet)\n"
		if err := os.WriteFile(s.HandoffPath(), []byte(skel), 0o644); err != nil {
			return Status{}, err
		}
	}
	boot, err := s.bootPrompt(ctx, respawn)
	if err != nil {
		return Status{}, err
	}
	bootPath := filepath.Join(s.dir(), "boot.md")
	if err := os.WriteFile(bootPath, []byte(boot), 0o644); err != nil {
		return Status{}, err
	}
	id, err := s.svc.LaunchPinned(ctx, Session, s.svc.Config().DataDir, bootPath)
	if err != nil {
		return Status{}, err
	}
	b, _ := json.Marshal(state{ClaudeSessionID: id, StartedAt: time.Now().UTC().Format(time.RFC3339)})
	if err := os.WriteFile(s.statePath(), b, 0o644); err != nil {
		return Status{}, err
	}
	return s.Status(ctx)
}

// bootPrompt = orchestrator template + its handoff + a fresh coord brief.
func (s *Service) bootPrompt(ctx context.Context, respawn bool) (string, error) {
	role, err := prompts.Render(s.svc.Config().DataDir, "orchestrator.md.tmpl", prompts.OrchestratorData{
		DataDir: s.svc.Config().DataDir, HandoffPath: s.HandoffPath(),
	})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if respawn {
		b.WriteString("You are the coord orchestrator, restarted with a fresh context. Continue from your handoff below.\n\n")
	}
	b.WriteString(strings.TrimSpace(role) + "\n\n")
	handoff, err := os.ReadFile(s.HandoffPath())
	if err != nil {
		handoff = []byte("(no handoff yet)")
	}
	fmt.Fprintf(&b, "## Your handoff (%s)\n\n%s\n\n", s.HandoffPath(), strings.TrimSpace(string(handoff)))
	brief, err := Brief(ctx, s.svc)
	if err != nil {
		brief = "(coord brief failed: " + err.Error() + ")"
	}
	fmt.Fprintf(&b, "## Current state (coord brief)\n\n%s\n", strings.TrimSpace(brief))
	return b.String(), nil
}
