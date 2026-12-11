package main

import (
	"context"
	"os"
	"path/filepath"
	"sort"

	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/prwatch"
	"github.com/iszlai/tools/coord/internal/tasks"
	"github.com/iszlai/tools/coord/internal/term"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is the Wails-bound facade over the task service and terminal manager.
type App struct {
	ctx   context.Context
	tasks *tasks.Service
	terms *term.Manager
	pr    *prwatch.Watcher
}

func NewApp(svc *tasks.Service) *App {
	return &App{tasks: svc}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// startFeatures starts the background parts of each feature. Each feature owns its app_<feature>.go file.
func (a *App) startFeatures(ctx context.Context) {
	a.startInbox(ctx)
	a.startPR(ctx)
	a.startMessages(ctx)
	a.startLifecycle(ctx)
	a.startOrchestrator(ctx)
	a.startAuth(ctx)
}

func (a *App) shutdown(ctx context.Context) {
	if a.terms != nil {
		a.terms.CloseAll()
	}
	_ = a.tasks.Close()
}

func (a *App) ListTasks() ([]model.Task, error) { return a.tasks.List(a.ctx) }

func (a *App) GetTask(id string) (model.Task, error) { return a.tasks.Get(a.ctx, id) }

func (a *App) CreateTask(in model.NewTaskInput) (model.Task, error) {
	return a.tasks.Create(a.ctx, in)
}

// OpenTerminal attaches to a tmux session; output arrives as "term:data:<id>" events.
func (a *App) OpenTerminal(session string, cols, rows int) (string, error) {
	return a.terms.Open(session, cols, rows)
}

func (a *App) TermWrite(termID, dataBase64 string) error { return a.terms.Write(termID, dataBase64) }

func (a *App) TermResize(termID string, cols, rows int) error {
	return a.terms.Resize(termID, cols, rows)
}

// TermClose detaches the UI client; the tmux session keeps running.
func (a *App) TermClose(termID string) error { return a.terms.Close(termID) }

func (a *App) OpenURL(url string) { runtime.BrowserOpenURL(a.ctx, url) }

// PickRepo shows a directory chooser; returns "" if cancelled.
func (a *App) PickRepo() (string, error) {
	def := ""
	if home, err := os.UserHomeDir(); err == nil {
		def = filepath.Join(home, "repos")
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "Choose repository",
		DefaultDirectory:     def,
		CanCreateDirectories: false,
	})
}

// RecentRepos lists distinct repo paths from existing tasks, most recent first.
func (a *App) RecentRepos() []string {
	ts, err := a.tasks.List(a.ctx)
	if err != nil {
		return []string{}
	}
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].CreatedAt > ts[j].CreatedAt })
	seen := map[string]bool{}
	out := []string{}
	for _, t := range ts {
		if t.RepoPath == "" || seen[t.RepoPath] {
			continue
		}
		seen[t.RepoPath] = true
		out = append(out, t.RepoPath)
	}
	return out
}
