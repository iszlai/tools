// Package store is coord's SQLite state (coord.db): per-task metadata and an event log.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver
)

// ErrNotFound is returned when a task row does not exist.
var ErrNotFound = errors.New("store: task not found")

// Row is one tasks row.
type Row struct {
	ID, RepoPath, Branch, Worktree, TmuxSession, Stage string
	PRURL, LinearID, LinearURL, CreatedAt              string

	State, StateAt, ClaudeSessionID, ParentID string
	PRNumber                                  int
	PRState, CIState, ReviewState             string
	Unresolved                                int
	DeployPRURL                               string
	MergeState                                string
}

// Store wraps coord.db.
type Store struct{ db *sql.DB }

var migrations = []string{
	`CREATE TABLE tasks(
		id TEXT PRIMARY KEY, repo_path TEXT NOT NULL, branch TEXT NOT NULL, worktree TEXT NOT NULL,
		tmux_session TEXT NOT NULL, stage TEXT NOT NULL, pr_url TEXT NOT NULL DEFAULT '',
		linear_id TEXT NOT NULL DEFAULT '', linear_url TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL);
	CREATE TABLE events(
		id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL, ts TEXT NOT NULL,
		kind TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '');
	CREATE INDEX events_task ON events(task_id);`,
	// v2: columns and tables for slices S2-S11, added up front so feature work never touches migrations.
	`ALTER TABLE tasks ADD COLUMN state TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN state_at TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN claude_session_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN parent_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN pr_number INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE tasks ADD COLUMN pr_state TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN ci_state TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN review_state TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN unresolved INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE tasks ADD COLUMN deploy_pr_url TEXT NOT NULL DEFAULT '';
	CREATE TABLE inbox(
		id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL, kind TEXT NOT NULL,
		detail TEXT NOT NULL DEFAULT '', dedupe_key TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL, resolved_at TEXT NOT NULL DEFAULT '');
	CREATE INDEX inbox_open ON inbox(resolved_at, task_id);
	CREATE TABLE messages(
		id INTEGER PRIMARY KEY AUTOINCREMENT, from_task TEXT NOT NULL DEFAULT '', to_task TEXT NOT NULL,
		body TEXT NOT NULL, created_at TEXT NOT NULL, delivered_at TEXT NOT NULL DEFAULT '');
	CREATE TABLE posts(
		id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL, channel TEXT NOT NULL,
		body TEXT NOT NULL, created_at TEXT NOT NULL, posted_at TEXT NOT NULL DEFAULT '');`,
	// v3: GitHub merge state (CLEAN|DIRTY|BEHIND|BLOCKED|...) for conflict handling.
	`ALTER TABLE tasks ADD COLUMN merge_state TEXT NOT NULL DEFAULT '';`,
	// v4: PRs mentioned in a task's conversation (any branch, any repo); prwatch tracks them too.
	`CREATE TABLE task_prs(
		task_id TEXT NOT NULL, url TEXT NOT NULL, number INTEGER NOT NULL, seen_at TEXT NOT NULL,
		PRIMARY KEY(task_id, url));`,
}

// Open opens (and migrates) the database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) migrate() error {
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// InsertTask inserts a task row and a "created" event atomically.
func (s *Store) InsertTask(ctx context.Context, r Row) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO tasks(id,repo_path,branch,worktree,tmux_session,stage,pr_url,linear_id,linear_url,created_at,claude_session_id,parent_id)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, r.ID, r.RepoPath, r.Branch, r.Worktree, r.TmuxSession, r.Stage, r.PRURL, r.LinearID, r.LinearURL, r.CreatedAt, r.ClaudeSessionID, r.ParentID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO events(task_id,ts,kind,payload) VALUES(?,?,?,?)`,
		r.ID, time.Now().UTC().Format(time.RFC3339), "created", r.Branch); err != nil {
		return err
	}
	return tx.Commit()
}

const cols = `id,repo_path,branch,worktree,tmux_session,stage,pr_url,linear_id,linear_url,created_at,state,state_at,claude_session_id,parent_id,pr_number,pr_state,ci_state,review_state,unresolved,deploy_pr_url,merge_state`

func scan(sc interface{ Scan(...any) error }) (Row, error) {
	var r Row
	err := sc.Scan(&r.ID, &r.RepoPath, &r.Branch, &r.Worktree, &r.TmuxSession, &r.Stage, &r.PRURL, &r.LinearID, &r.LinearURL, &r.CreatedAt,
		&r.State, &r.StateAt, &r.ClaudeSessionID, &r.ParentID, &r.PRNumber, &r.PRState, &r.CIState, &r.ReviewState, &r.Unresolved, &r.DeployPRURL, &r.MergeState)
	return r, err
}

// Get returns one task row.
func (s *Store) Get(ctx context.Context, id string) (Row, error) {
	r, err := scan(s.db.QueryRowContext(ctx, `SELECT `+cols+` FROM tasks WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Row{}, ErrNotFound
	}
	return r, err
}

// List returns all task rows.
func (s *Store) List(ctx context.Context) ([]Row, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+cols+` FROM tasks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// updatable is the allowlist of tasks columns Update may set.
var updatable = map[string]bool{
	"stage": true, "pr_url": true, "linear_id": true, "linear_url": true, "state": true, "state_at": true,
	"claude_session_id": true, "parent_id": true, "pr_number": true, "pr_state": true, "ci_state": true,
	"review_state": true, "unresolved": true, "deploy_pr_url": true, "tmux_session": true, "merge_state": true,
}

// Update sets columns on one task row. Keys must be in the allowlist above.
func (s *Store) Update(ctx context.Context, id string, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	set := ""
	args := []any{}
	for k, v := range fields {
		if !updatable[k] {
			return fmt.Errorf("store: column %q is not updatable", k)
		}
		if set != "" {
			set += ","
		}
		set += k + "=?"
		args = append(args, v)
	}
	args = append(args, id)
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET `+set+` WHERE id=?`, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddEvent appends to the event log.
func (s *Store) AddEvent(ctx context.Context, taskID, kind, payload string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO events(task_id,ts,kind,payload) VALUES(?,?,?,?)`,
		taskID, time.Now().UTC().Format(time.RFC3339), kind, payload)
	return err
}

// TaskPR is a PR mentioned in a task's conversation.
type TaskPR struct {
	URL    string
	Number int
}

// AddTaskPR records a PR mentioned by a task; a repeat mention bumps it to the front.
func (s *Store) AddTaskPR(ctx context.Context, taskID, url string, number int) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO task_prs(task_id,url,number,seen_at) VALUES(?,?,?,?)
		ON CONFLICT(task_id,url) DO UPDATE SET seen_at=excluded.seen_at`,
		taskID, url, number, time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z"))
	return err
}

// TaskPRs lists the PRs mentioned by a task, most recently mentioned first.
func (s *Store) TaskPRs(ctx context.Context, taskID string) ([]TaskPR, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT url, number FROM task_prs WHERE task_id=? ORDER BY seen_at DESC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskPR
	for rows.Next() {
		var p TaskPR
		if err := rows.Scan(&p.URL, &p.Number); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DB exposes the handle for feature packages that own their own tables (inbox, messages, posts).
func (s *Store) DB() *sql.DB { return s.db }
