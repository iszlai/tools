package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/iszlai/tools/coord/internal/prompts"
)

// LaunchPinned starts claude in a new detached tmux session that belongs to no task (the orchestrator):
// no COORD_TASK and no hook settings, but COORD_DATA and the coord binary on PATH like Launch.
// It returns the Claude session id.
func (s *Service) LaunchPinned(ctx context.Context, session, cwd, promptPath string) (string, error) {
	if len(s.cfg.ClaudeCmd) == 0 {
		return "", errors.New("no claude command configured")
	}
	sessionID := newUUID()
	words := make([]string, 0, len(s.cfg.ClaudeCmd)+4)
	for _, w := range s.cfg.ClaudeCmd {
		words = append(words, shq(w))
	}
	words = append(words, "--session-id", shq(sessionID))
	if agents, err := prompts.AgentsJSON(s.cfg.DataDir); err == nil && agents != "" && agents != "{}" {
		words = append(words, "--agents", shq(agents))
	}
	script := `unset COORD_TASK; ` + strings.Join(words, " ") + ` "$(cat ` + shq(promptPath) + `)"; exec "${SHELL:-/bin/zsh}" -l`
	env := []string{"-e", "COORD_DATA=" + s.cfg.DataDir}
	if exe, err := os.Executable(); err == nil && filepath.Base(exe) == "coord" {
		env = append(env, "-e", "COORD_BIN="+exe, "-e", "PATH="+filepath.Dir(exe)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	args := append([]string{"new-session", "-d", "-s", session, "-x", "200", "-y", "50", "-c", cwd}, env...)
	if _, err := s.tmux(ctx, append(args, "sh", "-c", script)...); err != nil {
		return "", err
	}
	return sessionID, nil
}

// SessionLive reports whether a tmux session with exactly this name exists.
func (s *Service) SessionLive(ctx context.Context, session string) bool {
	return s.liveSessions(ctx)[session]
}

// KillSession ends a tmux session; it is fine if it is already gone.
func (s *Service) KillSession(ctx context.Context, session string) {
	_, _ = s.tmux(ctx, "kill-session", "-t", "="+session)
}

// TypeInto types text into a session's active pane and presses Enter.
func (s *Service) TypeInto(ctx context.Context, session, text string) error {
	return s.typeInto(ctx, session, text)
}
