// Package fork implements S7 (fork a task into a child task) and S7b (task-to-task info:
// `coord show`, `coord msg`, delivery of queued messages, "unblocked" notices).
package fork

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/store"
	"github.com/iszlai/tools/coord/internal/tasks"
	"github.com/iszlai/tools/coord/internal/th"
)

// Relations between a parent and the child forked from it.
const (
	RelNone        = "none"
	RelParentWaits = "parent-waits" // the parent is blocked by the child
	RelAfterParent = "after-parent" // the child is blocked by the parent
)

// Service is the fork and messaging backend.
type Service struct {
	tasks *tasks.Service
	th    th.Client
	db    *store.Store
	sql   *sql.DB
	inbox *inbox.Inbox
	cfg   config.Config
	now   func() time.Time
}

// New builds the service on top of the task service.
func New(svc *tasks.Service) *Service {
	cfg := svc.Config()
	return &Service{
		tasks: svc,
		th:    th.Client{Bin: cfg.ThBin, Board: filepath.Join(cfg.DataDir, ".taskhound.yaml")},
		db:    svc.Store(),
		sql:   svc.Store().DB(),
		inbox: inbox.New(svc.Store().DB()),
		cfg:   cfg,
		now:   time.Now,
	}
}

// Input is what Fork needs.
type Input struct {
	ParentID string
	Title    string
	Prompt   string
	RepoPath string // empty = the parent's repo
	Relation string // none (default) | parent-waits | after-parent
}

// Prefix is prepended to the child's prompt.
func Prefix(parentID, parentTitle string) string {
	return fmt.Sprintf("Forked from %s '%s'. Read its handoff first: `coord show %s`.", parentID, parentTitle, parentID)
}

// Fork creates a child task of ParentID and wires the requested th edge.
// If only the edge fails, the created task is returned together with the error.
func (s *Service) Fork(ctx context.Context, in Input) (model.Task, error) {
	rel := in.Relation
	if rel == "" {
		rel = RelNone
	}
	switch rel {
	case RelNone, RelParentWaits, RelAfterParent:
	default:
		return model.Task{}, fmt.Errorf("unknown relation %q (want none, parent-waits or after-parent)", in.Relation)
	}
	if in.ParentID == "" {
		return model.Task{}, errors.New("parent task is required (pass --parent or run inside a coord task)")
	}
	parent, err := s.tasks.Get(ctx, in.ParentID)
	if err != nil {
		return model.Task{}, fmt.Errorf("parent: %w", err)
	}
	repo := in.RepoPath
	if repo == "" {
		repo = parent.RepoPath
	}
	prompt := Prefix(parent.ID, parent.Title)
	if strings.TrimSpace(in.Prompt) != "" {
		prompt += "\n\n" + in.Prompt
	}
	child, err := s.tasks.Create(ctx, model.NewTaskInput{Title: in.Title, Prompt: prompt, RepoPath: repo, ParentID: parent.ID})
	if err != nil {
		return model.Task{}, err
	}
	_ = s.th.Comment(ctx, parent.ID, fmt.Sprintf("forked %s '%s'", child.ID, child.Title))
	switch rel {
	case RelParentWaits:
		err = s.th.AddBlockedBy(ctx, parent.ID, child.ID)
	case RelAfterParent:
		err = s.th.AddBlockedBy(ctx, child.ID, parent.ID)
	}
	if err != nil {
		return child, fmt.Errorf("task %s created, but the %s edge failed: %w", child.ID, rel, err)
	}
	_ = s.db.AddEvent(ctx, parent.ID, "fork", child.ID+" "+rel)
	return child, nil
}
