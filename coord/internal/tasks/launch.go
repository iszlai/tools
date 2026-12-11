package tasks

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/iszlai/tools/coord/internal/prompts"
	"os"
	"path/filepath"
	"strings"
)

// LaunchSpec describes one claude session to start in a new detached tmux session.
type LaunchSpec struct {
	TaskID     string
	Session    string // tmux session name, "coord-<id>"
	Worktree   string // cwd
	PromptPath string // file whose contents become claude's first message
	Resume     string // optional: claude session id to resume (`claude --resume`) instead of a new one
}

// HookSettingsPath is the per-session Claude settings file (hooks) coord passes via --settings.
// Written by the inbox feature (S2); if it does not exist, claude starts without it.
func (s *Service) HookSettingsPath() string {
	return filepath.Join(s.cfg.DataDir, "claude-settings.json")
}

// Launch starts claude in a new detached tmux session and returns the Claude session id it was given.
// The shell stays open after claude exits so the tmux session survives.
func (s *Service) Launch(ctx context.Context, sp LaunchSpec) (string, error) {
	if len(s.cfg.ClaudeCmd) == 0 {
		return "", errors.New("no claude command configured")
	}
	words := make([]string, 0, len(s.cfg.ClaudeCmd)+4)
	for _, w := range s.cfg.ClaudeCmd {
		words = append(words, shq(w))
	}
	sessionID := sp.Resume
	if sessionID != "" {
		words = append(words, "--resume", shq(sessionID))
	} else {
		sessionID = newUUID()
		words = append(words, "--session-id", shq(sessionID))
	}
	if _, err := os.Stat(s.HookSettingsPath()); err == nil {
		words = append(words, "--settings", shq(s.HookSettingsPath()))
	}
	// coord's subagents (side quests, investigation, PR review replies), editable in the Prompts view.
	if agents, err := prompts.AgentsJSON(s.cfg.DataDir); err == nil && agents != "" && agents != "{}" {
		words = append(words, "--agents", shq(agents))
	}
	pre, binEnv := coordOnPath()
	script := pre + strings.Join(words, " ") + ` "$(cat ` + shq(sp.PromptPath) + `)"; exec "${SHELL:-/bin/zsh}" -l`
	env := append([]string{"-e", "COORD_TASK=" + sp.TaskID, "-e", "COORD_DATA=" + s.cfg.DataDir}, binEnv...)
	args := append([]string{"new-session", "-d", "-s", sp.Session, "-x", "200", "-y", "50", "-c", sp.Worktree}, env...)
	if _, err := s.tmux(ctx, append(args, "sh", "-c", script)...); err != nil {
		return "", err
	}
	return sessionID, nil
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// SendToSession types text into the task's claude session and presses Enter, as if the user typed it.
func (s *Service) SendToSession(ctx context.Context, session, text string) error {
	if _, err := s.tmux(ctx, "send-keys", "-t", "="+session+":", "-l", text); err != nil {
		return err
	}
	_, err := s.tmux(ctx, "send-keys", "-t", "="+session+":", "Enter")
	return err
}

// coordOnPath puts the running coord binary on the session's PATH so workers can run `coord ask|fork|show|msg|set`.
// It returns a script prefix that exports PATH (tmux -e PATH does not reach the pane's process) and COORD_BIN for tmux -e.
func coordOnPath() (string, []string) {
	exe, err := os.Executable()
	if err != nil || filepath.Base(exe) != "coord" {
		return "", nil
	}
	return `export PATH=` + shq(filepath.Dir(exe)) + `:"$PATH"; `, []string{"-e", "COORD_BIN=" + exe}
}
