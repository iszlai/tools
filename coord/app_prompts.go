package main

import "github.com/iszlai/tools/coord/internal/prompts"

// S4 prompts view: the catalog of prompts, with user overrides in <dataDir>/prompts.

func (a *App) promptsDir() string { return a.tasks.Config().DataDir }

// ListPrompts returns every catalog entry, grouped in display order.
func (a *App) ListPrompts() []prompts.Entry { return prompts.List(a.promptsDir()) }

// GetPrompt returns an entry's current and default content.
func (a *App) GetPrompt(name string) (prompts.Prompt, error) {
	return prompts.Get(a.promptsDir(), name)
}

// SavePrompt validates and stores an override; template errors come back as the error.
func (a *App) SavePrompt(name, content string) error {
	return prompts.Save(a.promptsDir(), name, content)
}

// ResetPrompt deletes the override so the default applies.
func (a *App) ResetPrompt(name string) error { return prompts.Reset(a.promptsDir(), name) }

// PromptDiff is a unified diff from the default to the current content ("" if unchanged).
func (a *App) PromptDiff(name string) (string, error) {
	return prompts.DiffDefault(a.promptsDir(), name)
}
