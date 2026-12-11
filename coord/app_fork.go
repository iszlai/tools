package main

import (
	"context"
	"time"

	"github.com/iszlai/tools/coord/internal/fork"
	"github.com/iszlai/tools/coord/internal/model"
)

// S7/S7b fork + task-to-task messages.

func (a *App) forkSvc() *fork.Service { return fork.New(a.tasks) }

// startMessages delivers queued task-to-task messages to idle sessions and sends "unblocked" notices.
func (a *App) startMessages(ctx context.Context) {
	go a.forkSvc().Run(ctx, 3*time.Second)
}

// ForkTask creates a child of parentID. relation: none | parent-waits | after-parent. An empty repoPath uses the parent's.
func (a *App) ForkTask(parentID, title, prompt, repoPath, relation string) (model.Task, error) {
	return a.forkSvc().Fork(a.ctx, fork.Input{ParentID: parentID, Title: title, Prompt: prompt, RepoPath: repoPath, Relation: relation})
}
