package main

import (
	"github.com/iszlai/tools/coord/internal/posts"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// S6 Slack drafts + Linear link. coord only drafts: the user copies and posts to Slack by hand.

func (a *App) posts() *posts.Service {
	return posts.New(a.tasks.Store(), a.tasks, a.tasks.Config())
}

// DraftPost renders the Slack draft for a needs-post inbox item.
func (a *App) DraftPost(itemID int64) (posts.Draft, error) { return a.posts().Draft(a.ctx, itemID) }

// MarkPosted records that the user posted body and resolves the item.
func (a *App) MarkPosted(itemID int64, body string) error {
	return a.posts().MarkPosted(a.ctx, itemID, body)
}

// CopyText puts text on the system clipboard.
func (a *App) CopyText(text string) error { return runtime.ClipboardSetText(a.ctx, text) }
