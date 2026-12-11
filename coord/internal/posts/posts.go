// Package posts drafts the Slack messages behind needs-post inbox items and records that the
// user posted them. It never sends anything to Slack: the user copies the draft and posts it.
package posts

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/prompts"
	"github.com/iszlai/tools/coord/internal/store"
)

// Dedupe keys of needs-post items (raised by prwatch and the deploy slice).
const (
	KeyReview = "post-review"
	KeyDeploy = "post-deploy"
)

type target struct{ channel, template string }

// target maps a needs-post item to its channel (from config) and template.
func (s *Service) target(key string) (target, bool) {
	switch key {
	case KeyReview:
		return target{s.cfg.ReviewChannel, "slack/review-request.md.tmpl"}, true
	case KeyDeploy:
		return target{s.cfg.DeployChannel, "slack/deploy.md.tmpl"}, true
	}
	return target{}, false
}

// Tasks is the part of the tasks service drafts need (for the th title).
type Tasks interface {
	Get(ctx context.Context, id string) (model.Task, error)
}

// Draft is a rendered Slack message for one needs-post item.
type Draft struct {
	ItemID  int64  `json:"itemId"`
	TaskID  string `json:"taskId"`
	Channel string `json:"channel"`
	Body    string `json:"body"`
}

// Service drafts and records posts.
type Service struct {
	st    *store.Store
	tasks Tasks
	cfg   config.Config
}

// New builds a Service.
func New(st *store.Store, t Tasks, cfg config.Config) *Service {
	return &Service{st: st, tasks: t, cfg: cfg}
}

type item struct {
	taskID, kind, dedupeKey, resolvedAt string
}

func (s *Service) item(ctx context.Context, id int64) (item, error) {
	var it item
	err := s.st.DB().QueryRowContext(ctx, `SELECT task_id,kind,dedupe_key,resolved_at FROM inbox WHERE id=?`, id).
		Scan(&it.taskID, &it.kind, &it.dedupeKey, &it.resolvedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return it, fmt.Errorf("inbox item %d not found", id)
	}
	return it, err
}

func (s *Service) postItem(ctx context.Context, id int64) (item, target, error) {
	it, err := s.item(ctx, id)
	if err != nil {
		return it, target{}, err
	}
	if it.kind != inbox.NeedsPost {
		return it, target{}, fmt.Errorf("inbox item %d is %s, not %s", id, it.kind, inbox.NeedsPost)
	}
	tg, ok := s.target(it.dedupeKey)
	if !ok {
		return it, target{}, fmt.Errorf("inbox item %d: unknown post kind %q", id, it.dedupeKey)
	}
	return it, tg, nil
}

// Draft renders the Slack message for a needs-post item.
func (s *Service) Draft(ctx context.Context, itemID int64) (Draft, error) {
	it, tg, err := s.postItem(ctx, itemID)
	if err != nil {
		return Draft{}, err
	}
	t, err := s.tasks.Get(ctx, it.taskID)
	if err != nil {
		return Draft{}, err
	}
	var urls []string
	switch it.dedupeKey {
	case KeyReview:
		if t.PRURL != "" {
			urls = []string{t.PRURL}
		}
	case KeyDeploy:
		for _, u := range strings.Split(t.DeployPRURL, ",") {
			if u = strings.TrimSpace(u); u != "" {
				urls = append(urls, u)
			}
		}
	}
	if len(urls) == 0 {
		return Draft{}, fmt.Errorf("task %s has no PR to post yet", t.ID)
	}
	d := prompts.SlackData{
		ID: t.ID, Title: t.Title, PRURL: strings.Join(urls, "\n"), Repo: t.Repo,
		LinearID: t.LinearID, LinearURL: t.LinearURL,
	}
	if repo, n, ok := parsePR(urls[0]); ok {
		d.Repo, d.PRNumber = repo, n
	}
	if it.dedupeKey == KeyReview && t.PRNumber != 0 {
		d.PRNumber = t.PRNumber
	}
	// Summarise the task's own PR: deploy PR titles are generic.
	sumURL := urls[0]
	if t.PRURL != "" {
		sumURL = t.PRURL
	}
	d.Summary = s.summary(ctx, t, sumURL)
	body, err := prompts.Render(s.cfg.DataDir, tg.template, d)
	if err != nil {
		return Draft{}, err
	}
	return Draft{ItemID: itemID, TaskID: t.ID, Channel: tg.channel, Body: body}, nil
}

// MarkPosted records that the user posted body, resolves the item and logs a "posted" event.
func (s *Service) MarkPosted(ctx context.Context, itemID int64, body string) error {
	if strings.TrimSpace(body) == "" {
		return errors.New("empty post body")
	}
	it, tg, err := s.postItem(ctx, itemID)
	if err != nil {
		return err
	}
	if it.resolvedAt != "" {
		return fmt.Errorf("inbox item %d is already resolved", itemID)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO posts(task_id,channel,body,created_at,posted_at) VALUES(?,?,?,?,?)`,
		it.taskID, tg.channel, body, now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE inbox SET resolved_at=? WHERE id=?`, now, itemID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.st.AddEvent(ctx, it.taskID, "posted", tg.channel)
}

// summary is "<PR title> — <first meaningful body line>" from gh, or the task title if gh fails.
func (s *Service) summary(ctx context.Context, t model.Task, prURL string) string {
	dir := t.Worktree
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		dir = t.RepoPath
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			dir = ""
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.cfg.GhBin, "pr", "view", prURL, "--json", "title,body")
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return t.Title
	}
	var v struct{ Title, Body string }
	if json.Unmarshal(out.Bytes(), &v) != nil || strings.TrimSpace(v.Title) == "" {
		return t.Title
	}
	sum := strings.TrimSpace(v.Title)
	if line := firstLine(v.Body); line != "" {
		sum += " — " + line
	}
	return sum
}

// firstLine returns the first line of a PR body that says something: no headings, comments,
// rules, tables or fences; bullet markers stripped; capped at 200 runes.
func firstLine(body string) string {
	inComment, inFence := false, false
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if inComment {
			if strings.Contains(l, "-->") {
				inComment = false
			}
			continue
		}
		if strings.HasPrefix(l, "<!--") {
			inComment = !strings.Contains(l, "-->")
			continue
		}
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "|") || strings.Trim(l, "-*_= ") == "" {
			continue
		}
		for _, p := range []string{"- [ ] ", "- [x] ", "- ", "* ", "> "} {
			l = strings.TrimSpace(strings.TrimPrefix(l, p))
		}
		if l == "" {
			continue
		}
		if r := []rune(l); len(r) > 200 {
			l = string(r[:199]) + "…"
		}
		return l
	}
	return ""
}

// parsePR extracts repo and number from https://github.com/<owner>/<repo>/pull/<n>.
func parsePR(url string) (repo string, n int, ok bool) {
	i := strings.Index(url, "://")
	if i < 0 {
		return "", 0, false
	}
	parts := strings.Split(strings.TrimRight(url[i+3:], "/"), "/")
	if len(parts) < 5 || parts[3] != "pull" {
		return "", 0, false
	}
	n, err := strconv.Atoi(parts[4])
	if err != nil || parts[2] == "" {
		return "", 0, false
	}
	return parts[2], n, true
}
