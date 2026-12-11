// Package hook generates the Claude Code hook settings coord installs and handles the hook events.
package hook

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// SettingsFile is the file name inside the data dir that Launch passes to claude via --settings.
const SettingsFile = "claude-settings.json"

type command struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

type group struct {
	Matcher string    `json:"matcher"`
	Hooks   []command `json:"hooks"`
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Settings renders the settings JSON whose hooks run the coord binary at the absolute path bin.
func Settings(bin string) ([]byte, error) {
	q := shq(bin)
	cmd := func(args string) command {
		return command{Type: "command", Command: q + " " + args, Timeout: 10}
	}
	hooks := map[string][]group{
		"UserPromptSubmit": {{Hooks: []command{cmd("hook")}}},
		"PreToolUse":       {{Matcher: "", Hooks: []command{cmd("hook")}}},
		"Notification":     {{Hooks: []command{cmd("hook")}}},
		"Stop":             {{Hooks: []command{cmd("hook"), cmd("handoff-check")}}},
		"PreCompact":       {{Hooks: []command{cmd("handoff-check --precompact")}}},
	}
	b, err := json.MarshalIndent(map[string]any{"hooks": hooks}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// WriteSettings writes the settings file atomically, only when its content changed.
// It reports whether the file was (re)written.
func WriteSettings(path, bin string) (bool, error) {
	want, err := Settings(bin)
	if err != nil {
		return false, err
	}
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, want) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".claude-settings-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(want); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return false, err
	}
	return true, os.Rename(tmp.Name(), path)
}
