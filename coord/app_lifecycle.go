package main

import (
	"context"
	"fmt"

	"github.com/iszlai/tools/coord/internal/lifecycle"
)

// S8 merge -> deploy -> verify. The state lives in a package var because app.go (not ours) owns the App struct.
var lifecycleSvc *lifecycle.Service

func (a *App) startLifecycle(ctx context.Context) {
	svc := lifecycle.New(a.tasks, a.tasks.Config())
	if a.pr != nil {
		svc.PRs = a.pr
	}
	lifecycleSvc = svc
	go svc.Run(ctx)
}

func (a *App) lifecycle() (*lifecycle.Service, error) {
	if lifecycleSvc == nil {
		return nil, fmt.Errorf("lifecycle not started")
	}
	return lifecycleSvc, nil
}

// MergeMethod is the gh merge method the Merge button uses (squash|merge|rebase).
func (a *App) MergeMethod() string {
	if s, err := a.lifecycle(); err == nil {
		return s.Method
	}
	return "squash"
}

// MergeTask merges the task's PR with gh. Runs only on the user's click.
func (a *App) MergeTask(id string) error {
	s, err := a.lifecycle()
	if err != nil {
		return err
	}
	return s.Merge(a.ctx, id)
}

// StartDeploy opens the deploy window and types the deploy command without running it.
func (a *App) StartDeploy(id string) error {
	s, err := a.lifecycle()
	if err != nil {
		return err
	}
	return s.StartDeploy(a.ctx, id)
}

// VerifyTask sends the verification prompt to the worker.
func (a *App) VerifyTask(id string) error {
	s, err := a.lifecycle()
	if err != nil {
		return err
	}
	return s.Verify(a.ctx, id)
}

// ShowWindow selects a window ("claude" or "deploy") of the task's tmux session.
func (a *App) ShowWindow(id, name string) error {
	s, err := a.lifecycle()
	if err != nil {
		return err
	}
	return s.ShowWindow(a.ctx, id, name)
}
