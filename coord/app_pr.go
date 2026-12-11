package main

import (
	"context"
	"fmt"

	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/prwatch"
)

// S5 PR tracking.

func (a *App) startPR(ctx context.Context) {
	a.pr = prwatch.New(a.tasks, inbox.New(a.tasks.Store().DB()), a.tasks.Config())
	go a.pr.Run(ctx)
}

// RefreshPR re-checks GitHub for one task now and returns the updated task.
func (a *App) RefreshPR(id string) (model.Task, error) {
	if a.pr == nil {
		return model.Task{}, fmt.Errorf("pr watcher not started")
	}
	return a.pr.CheckNow(a.ctx, id)
}

// AddressComments asks the worker to deal with unresolved review threads and failing CI.
func (a *App) AddressComments(id string) error {
	t, err := a.tasks.Get(a.ctx, id)
	if err != nil {
		return err
	}
	if t.PRNumber == 0 {
		return fmt.Errorf("task %s has no PR yet", id)
	}
	return a.tasks.SendToSession(a.ctx, t.TmuxSession, prwatch.AddressPrompt(t))
}
