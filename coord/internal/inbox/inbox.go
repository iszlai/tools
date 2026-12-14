// Package inbox is the "waiting on me" queue in coord.db. Any feature adds items; the UI lists and resolves them.
package inbox

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/model"
)

// Kinds of items.
const (
	NeedsAnswer   = "needs-answer"
	NeedsReview   = "needs-review"
	NeedsPost     = "needs-post"
	NeedsApproval = "needs-approval"
	NeedsDeploy   = "needs-deploy"
	NeedsVerify   = "needs-verify"
	Message       = "message"
)

type Inbox struct{ db *sql.DB }

func New(db *sql.DB) *Inbox { return &Inbox{db: db} }

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// Add opens an item. If an open item with the same task and dedupeKey (default: kind) exists,
// its detail is refreshed instead and its id returned.
func (b *Inbox) Add(ctx context.Context, taskID, kind, detail, dedupeKey string) (int64, error) {
	if dedupeKey == "" {
		dedupeKey = kind
	}
	var id int64
	err := b.db.QueryRowContext(ctx, `SELECT id FROM inbox WHERE task_id=? AND dedupe_key=? AND resolved_at=''`, taskID, dedupeKey).Scan(&id)
	if err == nil {
		_, err = b.db.ExecContext(ctx, `UPDATE inbox SET detail=? WHERE id=?`, detail, id)
		return id, err
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := b.db.ExecContext(ctx, `INSERT INTO inbox(task_id,kind,detail,dedupe_key,created_at) VALUES(?,?,?,?,?)`,
		taskID, kind, detail, dedupeKey, now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Resolve closes one item by id.
func (b *Inbox) Resolve(ctx context.Context, id int64) error {
	_, err := b.db.ExecContext(ctx, `UPDATE inbox SET resolved_at=? WHERE id=? AND resolved_at=''`, now(), id)
	return err
}

// ResolveKey closes the open item for task+dedupeKey (default: kind), if any.
func (b *Inbox) ResolveKey(ctx context.Context, taskID, dedupeKey string) error {
	_, err := b.db.ExecContext(ctx, `UPDATE inbox SET resolved_at=? WHERE task_id=? AND dedupe_key=? AND resolved_at=''`, now(), taskID, dedupeKey)
	return err
}

// ResolveKinds closes the task's open items of the given kinds (all kinds when none are given).
func (b *Inbox) ResolveKinds(ctx context.Context, taskID string, kinds ...string) error {
	q, args := `UPDATE inbox SET resolved_at=? WHERE task_id=? AND resolved_at=''`, []any{now(), taskID}
	if len(kinds) > 0 {
		q += ` AND kind IN (?` + strings.Repeat(",?", len(kinds)-1) + `)`
		for _, k := range kinds {
			args = append(args, k)
		}
	}
	_, err := b.db.ExecContext(ctx, q, args...)
	return err
}

// Open lists unresolved items, newest first. TaskTitle is left empty for the caller to fill.
func (b *Inbox) Open(ctx context.Context) ([]model.InboxItem, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT id,task_id,kind,detail,created_at FROM inbox WHERE resolved_at='' ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.InboxItem
	for rows.Next() {
		var it model.InboxItem
		if err := rows.Scan(&it.ID, &it.TaskID, &it.Kind, &it.Detail, &it.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
