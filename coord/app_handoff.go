package main

import (
	"errors"
	"os"
	"os/exec"
)

// Handoff is a task's handoff.md as shown in the Handoff panel.
type Handoff struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Modified string `json:"modified"` // RFC3339, empty if the file is missing
}

// GetHandoff reads the task's handoff.md.
func (a *App) GetHandoff(id string) (Handoff, error) {
	p := a.tasks.HandoffPath(id)
	h := Handoff{Path: p}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	h.Content = string(b)
	if st, err := os.Stat(p); err == nil {
		h.Modified = st.ModTime().UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	return h, nil
}

// OpenHandoffInEditor opens the task's handoff.md in the default text editor.
func (a *App) OpenHandoffInEditor(id string) error {
	return exec.Command("open", "-t", a.tasks.HandoffPath(id)).Run()
}
