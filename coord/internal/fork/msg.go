package fork

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
)

// Rate limit: at most rateMax messages per (from, to) pair within rateWindow.
const (
	rateMax    = 5
	rateWindow = 10 * time.Minute

	// FromUser is the sender recorded when `coord msg` runs outside a task.
	FromUser = "user"
	// FromCoord is the sender of automatic notices.
	FromCoord = "coord"
)

// ErrRateLimited is returned by Send when a pair is messaging too much.
var ErrRateLimited = errors.New("message rate limit reached")

func (s *Service) stamp() string { return s.now().UTC().Format(time.RFC3339) }

// Send queues a message for task `to`. An empty from means the user.
func (s *Service) Send(ctx context.Context, from, to, body string) (int64, error) {
	if from == "" {
		from = FromUser
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return 0, errors.New("message is empty")
	}
	if _, err := s.db.Get(ctx, to); err != nil {
		return 0, fmt.Errorf("target task %s: %w", to, err)
	}
	var n int
	since := s.now().Add(-rateWindow).UTC().Format(time.RFC3339)
	if err := s.sql.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE from_task=? AND to_task=? AND created_at>?`, from, to, since).Scan(&n); err != nil {
		return 0, err
	}
	if n >= rateMax {
		inboxTask := from
		if _, err := s.db.Get(ctx, inboxTask); err != nil {
			inboxTask = to
		}
		_, _ = s.inbox.Add(ctx, inboxTask, inbox.Message,
			fmt.Sprintf("%s is messaging %s a lot; check for a loop", from, to), "msgloop:"+from+">"+to)
		return 0, fmt.Errorf("%w: %d messages from %s to %s in the last %d minutes; wait, or check for a loop",
			ErrRateLimited, n, from, to, int(rateWindow.Minutes()))
	}
	return s.enqueue(ctx, from, to, body)
}

func (s *Service) enqueue(ctx context.Context, from, to, body string) (int64, error) {
	res, err := s.sql.ExecContext(ctx, `INSERT INTO messages(from_task,to_task,body,created_at) VALUES(?,?,?,?)`, from, to, body, s.stamp())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

type pending struct {
	id             int64
	from, to, body string
}

func (s *Service) undelivered(ctx context.Context) ([]pending, error) {
	rows, err := s.sql.QueryContext(ctx, `SELECT id,from_task,to_task,body FROM messages WHERE delivered_at='' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.from, &p.to, &p.body); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Deliver types queued messages into idle, live sessions. It returns how many it delivered.
// A target that receives a message is marked working at once, so the next message waits for its Stop hook.
func (s *Service) Deliver(ctx context.Context, byID map[string]model.Task) (int, error) {
	msgs, err := s.undelivered(ctx)
	if err != nil || len(msgs) == 0 {
		return 0, err
	}
	n := 0
	for _, m := range msgs {
		t, ok := byID[m.to]
		if !ok || !t.SessionLive || t.State != "idle" {
			continue
		}
		text := "coord msg from " + m.from + ": " + strings.Join(strings.Fields(m.body), " ")
		if err := s.tasks.SendToSession(ctx, t.TmuxSession, text); err != nil {
			slog.Warn("fork: deliver message", "id", m.id, "to", m.to, "err", err)
			continue
		}
		now := s.stamp()
		if _, err := s.sql.ExecContext(ctx, `UPDATE messages SET delivered_at=? WHERE id=?`, now, m.id); err != nil {
			return n, err
		}
		_ = s.db.AddEvent(ctx, m.to, "message-delivered", fmt.Sprintf("#%d from %s", m.id, m.from))
		if err := s.db.Update(ctx, m.to, map[string]any{"state": "working", "state_at": now}); err != nil {
			return n, err
		}
		t.State = "working"
		byID[m.to] = t
		n++
	}
	return n, nil
}

// preMerge stages: a task in any other stage counts as merged or later.
var preMerge = map[string]bool{"": true, "working": true, "pr-open": true, "in-review": true, "approved": true}

func finished(t model.Task) (string, bool) {
	if t.Status == "done" {
		return "done", true
	}
	if !preMerge[t.Stage] {
		return "merged", true
	}
	return "", false
}

// Notify tells dependents of a merged/done task that they may be unblocked, once per (task, dependent).
func (s *Service) Notify(ctx context.Context, byID map[string]model.Task) (int, error) {
	anyDone := false
	for _, t := range byID {
		if _, ok := finished(t); ok {
			anyDone = true
			break
		}
	}
	if !anyDone {
		return 0, nil
	}
	graph, err := s.th.ListDetail(ctx, "coord")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range graph {
		t, ok := byID[d.ID]
		if !ok {
			continue
		}
		word, ok := finished(t)
		if !ok {
			continue
		}
		for _, dep := range d.Blocks {
			dt, ok := byID[dep]
			if !ok || dt.Status == "done" {
				continue
			}
			var seen int
			if err := s.sql.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE task_id=? AND kind='unblocked-notified' AND payload=?`, t.ID, dep).Scan(&seen); err != nil {
				return n, err
			}
			if seen > 0 {
				continue
			}
			body := fmt.Sprintf("%s '%s' is %s — you may be unblocked.", t.ID, t.Title, word)
			if _, err := s.enqueue(ctx, FromCoord, dep, body); err != nil {
				return n, err
			}
			if err := s.db.AddEvent(ctx, t.ID, "unblocked-notified", dep); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// Tick runs one pass: unblocked notices, then delivery.
func (s *Service) Tick(ctx context.Context) error {
	list, err := s.tasks.List(ctx)
	if err != nil {
		return err
	}
	byID := make(map[string]model.Task, len(list))
	for _, t := range list {
		byID[t.ID] = t
	}
	if _, err := s.Notify(ctx, byID); err != nil {
		slog.Warn("fork: unblocked notices", "err", err)
	}
	_, err = s.Deliver(ctx, byID)
	return err
}

// Run ticks every interval until ctx is cancelled.
func (s *Service) Run(ctx context.Context, interval time.Duration) {
	tk := time.NewTicker(interval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("fork: tick", "err", err)
			}
		}
	}
}
