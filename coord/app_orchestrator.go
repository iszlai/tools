package main

import (
	"context"

	"github.com/iszlai/tools/coord/internal/orchestrator"
)

// S9 orchestrator pane: a pinned claude session in the data dir, started lazily from the UI.

func (a *App) orch() *orchestrator.Service { return orchestrator.New(a.tasks) }

// startOrchestrator does nothing on purpose: the orchestrator starts only when the user clicks
// "Start orchestrator", so no tokens are spent unasked.
func (a *App) startOrchestrator(ctx context.Context) {}

// OrchestratorStatus reports whether the coord-orchestrator session is live.
func (a *App) OrchestratorStatus() (orchestrator.Status, error) { return a.orch().Status(a.ctx) }

// StartOrchestrator launches the orchestrator if it is not running; a no-op when it is.
func (a *App) StartOrchestrator() (orchestrator.Status, error) { return a.orch().Start(a.ctx) }

// RespawnOrchestrator restarts its claude with a fresh context (graceful: handoff first, can take minutes).
func (a *App) RespawnOrchestrator(graceful bool) (orchestrator.Status, error) {
	return a.orch().Respawn(a.ctx, graceful)
}
