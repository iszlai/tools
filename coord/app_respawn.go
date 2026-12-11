package main

import "github.com/iszlai/tools/coord/internal/model"

// RespawnTask restarts the task's claude session with a fresh context. It blocks until the new
// session is running (a graceful respawn can take up to a few minutes); the UI shows a spinner.
func (a *App) RespawnTask(id string, graceful bool) (model.Task, error) {
	return a.tasks.Respawn(a.ctx, id, graceful)
}

// RecoverTask restarts a task whose tmux session is gone, resuming the same claude conversation
// when possible (otherwise a fresh session from the handoff).
func (a *App) RecoverTask(id string) (model.Task, error) {
	return a.tasks.Recover(a.ctx, id)
}
