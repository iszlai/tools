package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/hook"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
)

// S2 "Waiting on me": inbox bindings, hook settings install and macOS notifications.

func (a *App) inbox() *inbox.Inbox { return inbox.New(a.tasks.Store().DB()) }

func (a *App) startInbox(ctx context.Context) {
	cfg := a.tasks.Config()
	if bin, err := os.Executable(); err != nil {
		log.Printf("inbox: executable path: %v", err)
	} else if _, err := hook.WriteSettings(filepath.Join(cfg.DataDir, hook.SettingsFile), bin); err != nil {
		log.Printf("inbox: write hook settings: %v", err)
	}

	seen := map[int64]bool{}
	if items, err := a.inbox().Open(ctx); err == nil {
		for _, it := range items {
			seen[it.ID] = true
		}
	}
	go func() {
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			items, err := a.inbox().Open(ctx)
			if err != nil {
				continue
			}
			fresh := false
			for _, it := range items {
				if !seen[it.ID] {
					fresh = true
				}
			}
			if !fresh {
				continue
			}
			titled, err := a.ListInbox() // fills task titles; only when something is new
			if err != nil {
				titled = items
			}
			for _, it := range titled {
				if seen[it.ID] {
					continue
				}
				seen[it.ID] = true
				notify(it)
			}
		}
	}()
}

// notify posts a macOS notification for one inbox item.
func notify(it model.InboxItem) {
	body := it.Detail
	if body == "" {
		body = it.Kind
	}
	sub := it.TaskID
	if it.TaskTitle != "" {
		sub += " " + it.TaskTitle
	}
	script := `display notification ` + appleScriptString(body) + ` with title "coord" subtitle ` + appleScriptString(sub)
	_ = exec.Command("osascript", "-e", script).Run()
}

func appleScriptString(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", " ", "\r", " ").Replace(s)
	return `"` + s + `"`
}

// ListInbox returns open waiting-on-me items, newest first.
func (a *App) ListInbox() ([]model.InboxItem, error) {
	items, err := a.inbox().Open(a.ctx)
	if err != nil {
		return nil, err
	}
	titles := map[string]string{}
	if ts, err := a.tasks.List(a.ctx); err == nil {
		for _, t := range ts {
			titles[t.ID] = t.Title
		}
	}
	for i := range items {
		items[i].TaskTitle = titles[items[i].TaskID]
	}
	if items == nil {
		items = []model.InboxItem{}
	}
	return items, nil
}

// ResolveInbox marks one item done.
func (a *App) ResolveInbox(id int64) error { return a.inbox().Resolve(a.ctx, id) }
