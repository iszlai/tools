// Package prwatch tracks the GitHub PR behind each task: CI, review state, unresolved threads,
// the lifecycle stage and the inbox items that follow from them.
package prwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/store"
)

// Interval is how often the background loop polls GitHub.
const Interval = 60 * time.Second

const maxConcurrent = 3

// Dedupe keys of the inbox items this package owns.
const (
	keyPost   = "post-review"
	keyReview = "review"
	keyMerge  = "merge"
)

// Tasks is the part of the tasks service the watcher needs.
type Tasks interface {
	List(ctx context.Context) ([]model.Task, error)
	Get(ctx context.Context, id string) (model.Task, error)
	Store() *store.Store
	SendToSession(ctx context.Context, session, text string) error
}

// Watcher polls gh for every active task.
type Watcher struct {
	tasks Tasks
	inbox *inbox.Inbox
	cfg   config.Config
	log   *slog.Logger
	sem   chan struct{}

	meOnce sync.Once
	me     string // gh user login
}

// New builds a Watcher.
func New(t Tasks, ib *inbox.Inbox, cfg config.Config) *Watcher {
	return &Watcher{tasks: t, inbox: ib, cfg: cfg, log: slog.Default().With("component", "prwatch"), sem: make(chan struct{}, maxConcurrent)}
}

// Run checks all active tasks now and then every Interval until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	w.CheckAll(ctx)
	tick := time.NewTicker(Interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			w.CheckAll(ctx)
		}
	}
}

// CheckAll checks every task that is not done and not yet merged, at most maxConcurrent at a time.
func (w *Watcher) CheckAll(ctx context.Context) {
	ts, err := w.tasks.List(ctx)
	if err != nil {
		w.log.Warn("list tasks", "err", err)
		return
	}
	var wg sync.WaitGroup
	for _, t := range ts {
		if t.Status == "done" || rank(t.Stage) < 0 || rank(t.Stage) >= rank("merged") {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case w.sem <- struct{}{}:
				defer func() { <-w.sem }()
			case <-ctx.Done():
				return
			}
			if err := w.Check(ctx, t); err != nil {
				w.log.Warn("pr check failed", "task", t.ID, "err", err)
			}
		}()
	}
	wg.Wait()
}

// CheckNow checks one task immediately and returns it refreshed.
func (w *Watcher) CheckNow(ctx context.Context, id string) (model.Task, error) {
	t, err := w.tasks.Get(ctx, id)
	if err != nil {
		return model.Task{}, err
	}
	if err := w.Check(ctx, t); err != nil {
		return t, err
	}
	return w.tasks.Get(ctx, id)
}

var stages = []string{"working", "pr-open", "in-review", "approved", "merged"}

// rank orders the stages this package manages; stages owned by other slices return -1.
func rank(stage string) int {
	for i, s := range stages {
		if s == stage {
			return i
		}
	}
	return -1
}

type prListItem struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	State  string `json:"state"`
}

type prView struct {
	Number            int               `json:"number"`
	URL               string            `json:"url"`
	State             string            `json:"state"`
	IsDraft           bool              `json:"isDraft"`
	ReviewDecision    string            `json:"reviewDecision"`
	StatusCheckRollup []json.RawMessage `json:"statusCheckRollup"`
	Reviews           []json.RawMessage `json:"reviews"`
	MergeStateStatus  string            `json:"mergeStateStatus"`
	Mergeable         string            `json:"mergeable"`
	HeadRefOid        string            `json:"headRefOid"`
	BaseRefName       string            `json:"baseRefName"`
	MergedAt          string            `json:"mergedAt"`
	Author            struct {
		Login string `json:"login"`
	} `json:"author"`
}

const viewFields = "number,url,state,isDraft,reviewDecision,statusCheckRollup,mergeStateStatus,mergeable,headRefName,headRefOid,baseRefName,reviews,mergedAt,author"

// maxLinked caps how many PRs mentioned in a task's conversation are looked at per check.
const maxLinked = 5

func (w *Watcher) gh(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, w.cfg.GhBin, args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("gh %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// Check refreshes one task's PR data, stage and inbox items. gh problems are returned, never fatal.
func (w *Watcher) Check(ctx context.Context, t model.Task) error {
	dir := t.Worktree
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		dir = t.RepoPath
	}
	v, found, err := w.branchPR(ctx, dir, t.Branch)
	if err != nil {
		return err
	}
	// Without a PR from its own branch, track a PR mentioned in the conversation. Someone else's PR
	// only drives the stage (so a merge still leads to deploy): no posts, review items or conflict nudges.
	foreign := false
	if !found {
		if v, found, err = w.linkedPR(ctx, dir, t); err != nil || !found {
			return err
		}
		foreign = !w.mine(ctx, dir, v.Author.Login)
	}

	row, err := w.tasks.Store().Get(ctx, t.ID)
	if err != nil {
		return err
	}
	unresolved := row.Unresolved
	if !foreign {
		if n, err := w.unresolved(ctx, dir, v.URL, v.Number); err != nil {
			w.log.Warn("review threads unavailable", "task", t.ID, "err", err)
		} else {
			unresolved = n
		}
	}
	if err := w.apply(ctx, row, v, unresolved, foreign); err != nil {
		return err
	}
	if foreign {
		return nil
	}
	return w.conflict(ctx, row, v)
}

// branchPR returns the PR whose head is the task's branch.
func (w *Watcher) branchPR(ctx context.Context, dir, branch string) (prView, bool, error) {
	if branch == "" {
		return prView{}, false, nil
	}
	out, err := w.gh(ctx, dir, "pr", "list", "--head", branch, "--state", "all", "--json", "number,url,state", "--limit", "1")
	if err != nil {
		return prView{}, false, err
	}
	var list []prListItem
	if err := json.Unmarshal(out, &list); err != nil {
		return prView{}, false, fmt.Errorf("parse pr list: %w", err)
	}
	if len(list) == 0 {
		return prView{}, false, nil // no PR yet: stage stays as is (working)
	}
	v, err := w.view(ctx, dir, fmt.Sprint(list[0].Number))
	if err != nil {
		return prView{}, false, err
	}
	if v.URL == "" {
		v.URL = list[0].URL
	}
	if v.Number == 0 {
		v.Number = list[0].Number
	}
	return v, true, nil
}

// linkedPR picks among the PRs mentioned in the task's conversation: the most recently mentioned
// open one, else the most recently mentioned one merged after the task was created.
func (w *Watcher) linkedPR(ctx context.Context, dir string, t model.Task) (prView, bool, error) {
	prs, err := w.tasks.Store().TaskPRs(ctx, t.ID)
	if err != nil || len(prs) == 0 {
		return prView{}, false, err
	}
	if len(prs) > maxLinked {
		prs = prs[:maxLinked]
	}
	created, _ := time.Parse(time.RFC3339, t.CreatedAt)
	var merged *prView
	for _, p := range prs {
		v, err := w.view(ctx, dir, p.URL)
		if err != nil {
			w.log.Warn("linked pr unavailable", "task", t.ID, "pr", p.URL, "err", err)
			continue
		}
		if v.URL == "" {
			v.URL = p.URL
		}
		if v.Number == 0 {
			v.Number = p.Number
		}
		switch strings.ToUpper(v.State) {
		case "OPEN":
			return v, true, nil
		case "MERGED":
			at, err := time.Parse(time.RFC3339, v.MergedAt)
			if merged == nil && (err != nil || created.IsZero() || !at.Before(created)) {
				merged = &v
			}
		}
	}
	if merged != nil {
		return *merged, true, nil
	}
	return prView{}, false, nil
}

func (w *Watcher) view(ctx context.Context, dir, ref string) (prView, error) {
	out, err := w.gh(ctx, dir, "pr", "view", ref, "--json", viewFields)
	if err != nil {
		return prView{}, err
	}
	var v prView
	if err := json.Unmarshal(out, &v); err != nil {
		return prView{}, fmt.Errorf("parse pr view: %w", err)
	}
	return v, nil
}

// mine reports whether login is the gh user (looked up once).
func (w *Watcher) mine(ctx context.Context, dir, login string) bool {
	w.meOnce.Do(func() {
		if out, err := w.gh(ctx, dir, "api", "user", "--jq", ".login"); err == nil {
			w.me = strings.TrimSpace(string(out))
		}
	})
	return login != "" && strings.EqualFold(login, w.me)
}

// conflicted reports whether GitHub says the PR cannot merge because of conflicts.
func conflicted(v prView) bool {
	return strings.EqualFold(v.Mergeable, "CONFLICTING") || strings.EqualFold(v.MergeStateStatus, "DIRTY")
}

// conflict asks an idle worker to resolve merge conflicts, once per PR head commit, so the PR is
// mergeable by the time it is reviewed. A busy worker is asked on a later poll.
func (w *Watcher) conflict(ctx context.Context, row store.Row, v prView) error {
	st := strings.ToUpper(v.State)
	if st != "OPEN" || !conflicted(v) || row.State != "idle" || row.TmuxSession == "" {
		return nil
	}
	key := fmt.Sprintf("%d@%s", v.Number, v.HeadRefOid)
	if done, err := w.hasEvent(ctx, row.ID, "conflict-nudge", key); err != nil || done {
		return err
	}
	if err := w.tasks.SendToSession(ctx, row.TmuxSession, ConflictPrompt(v.Number, v.URL, v.BaseRefName)); err != nil {
		return fmt.Errorf("conflict nudge %s: %w", row.ID, err)
	}
	return w.tasks.Store().AddEvent(ctx, row.ID, "conflict-nudge", key)
}

const conflictPrompt = "coord: PR #%d (%s) has merge conflicts with %s. Fetch and merge the latest %s from origin into your branch, " +
	"resolve every conflict keeping the intent of both sides, run the relevant tests, and push. " +
	"If a conflict needs a decision from me, stop and ask instead of guessing. Summarise what you resolved."

// ConflictPrompt is typed into the worker's session when its PR has conflicts.
func ConflictPrompt(number int, url, base string) string {
	if base == "" {
		base = "the base branch"
	}
	return fmt.Sprintf(conflictPrompt, number, url, base, base)
}

func (w *Watcher) unresolved(ctx context.Context, dir, url string, number int) (int, error) {
	owner, repo, ok := parseRepo(url)
	if !ok {
		return 0, fmt.Errorf("cannot parse owner/repo from %q", url)
	}
	const q = `query($owner:String!,$repo:String!,$number:Int!){repository(owner:$owner,name:$repo){pullRequest(number:$number){reviewThreads(first:100){nodes{isResolved}}}}}`
	out, err := w.gh(ctx, dir, "api", "graphql", "-f", "query="+q, "-f", "owner="+owner, "-f", "repo="+repo, "-F", fmt.Sprintf("number=%d", number))
	if err != nil {
		return 0, err
	}
	var r struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						Nodes []struct {
							IsResolved bool `json:"isResolved"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return 0, fmt.Errorf("parse threads: %w", err)
	}
	n := 0
	for _, th := range r.Data.Repository.PullRequest.ReviewThreads.Nodes {
		if !th.IsResolved {
			n++
		}
	}
	return n, nil
}

// parseRepo extracts owner and repo from https://github.com/<owner>/<repo>/pull/<n>.
func parseRepo(url string) (owner, repo string, ok bool) {
	i := strings.Index(url, "://")
	if i < 0 {
		return "", "", false
	}
	parts := strings.Split(url[i+3:], "/")
	if len(parts) < 3 || parts[1] == "" || parts[2] == "" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

// summarizeCI folds statusCheckRollup entries into SUCCESS / FAILURE / PENDING / "". Failure wins, then pending.
func summarizeCI(checks []json.RawMessage) string {
	if len(checks) == 0 {
		return ""
	}
	failed, pending := false, false
	for _, raw := range checks {
		var c struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			State      string `json:"state"`
		}
		if json.Unmarshal(raw, &c) != nil {
			continue
		}
		switch strings.ToUpper(c.Conclusion) {
		case "FAILURE", "TIMED_OUT", "CANCELLED", "STARTUP_FAILURE", "ACTION_REQUIRED":
			failed = true
		}
		switch strings.ToUpper(c.State) {
		case "FAILURE", "ERROR":
			failed = true
		case "PENDING", "EXPECTED":
			pending = true
		}
		if c.Status != "" && strings.ToUpper(c.Status) != "COMPLETED" {
			pending = true
		}
	}
	switch {
	case failed:
		return "FAILURE"
	case pending:
		return "PENDING"
	}
	return "SUCCESS"
}

func (w *Watcher) hasEvent(ctx context.Context, taskID, kind, payload string) (bool, error) {
	var n int
	err := w.tasks.Store().DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM events WHERE task_id=? AND kind=? AND payload=?`, taskID, kind, payload).Scan(&n)
	return n > 0, err
}

func (w *Watcher) apply(ctx context.Context, row store.Row, v prView, unresolved int, foreign bool) error {
	st := w.tasks.Store()
	ci := summarizeCI(v.StatusCheckRollup)
	// PRState keeps GitHub's OPEN|MERGED|CLOSED; an open draft is stored as DRAFT so the UI can show it.
	prState := strings.ToUpper(v.State)
	if prState == "OPEN" && v.IsDraft {
		prState = "DRAFT"
	}
	open := prState == "OPEN" || prState == "DRAFT"
	review := strings.ToUpper(v.ReviewDecision)

	want := rank("working")
	switch {
	case prState == "MERGED":
		want = rank("merged")
	case open && review == "APPROVED" && ci == "SUCCESS" && prState == "OPEN":
		want = rank("approved")
	case open && (review == "APPROVED" || review == "CHANGES_REQUESTED" || len(v.Reviews) > 0 || unresolved > 0):
		want = rank("in-review")
	case open:
		want = rank("pr-open")
	}

	fields := map[string]any{}
	set := func(col string, old, nu any) {
		if old != nu {
			fields[col] = nu
		}
	}
	set("pr_url", row.PRURL, v.URL)
	set("pr_number", row.PRNumber, v.Number)
	set("pr_state", row.PRState, prState)
	set("ci_state", row.CIState, ci)
	set("review_state", row.ReviewState, review)
	set("unresolved", row.Unresolved, unresolved)
	set("merge_state", row.MergeState, strings.ToUpper(v.MergeStateStatus))
	if cur := rank(row.Stage); cur >= 0 && want > cur {
		fields["stage"] = stages[want]
	}
	if len(fields) > 0 {
		if err := st.Update(ctx, row.ID, fields); err != nil {
			return err
		}
		if _, ok := fields["stage"]; ok {
			_ = st.AddEvent(ctx, row.ID, "stage", fmt.Sprint(row.Stage, " -> ", fields["stage"]))
		}
		_ = st.AddEvent(ctx, row.ID, "pr-update", fmt.Sprintf("#%d %s ci=%s review=%s unresolved=%d", v.Number, prState, ci, review, unresolved))
	}

	// Inbox. Someone else's PR raises nothing here.
	if foreign {
		return nil
	}
	var errs []error
	note := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	seen, err := w.hasEvent(ctx, row.ID, "pr-seen", v.URL)
	if err != nil {
		return err
	}
	if !seen {
		_ = st.AddEvent(ctx, row.ID, "pr-seen", v.URL)
		if open {
			_, err := w.inbox.Add(ctx, row.ID, inbox.NeedsPost, fmt.Sprintf("Post PR #%d for review", v.Number), keyPost)
			note(err)
		}
	}
	if !open {
		note(w.inbox.ResolveKey(ctx, row.ID, keyReview))
		note(w.inbox.ResolveKey(ctx, row.ID, keyMerge))
		return errors.Join(errs...)
	}
	var reasons []string
	if unresolved > 0 {
		s := "s"
		if unresolved == 1 {
			s = ""
		}
		reasons = append(reasons, fmt.Sprintf("%d unresolved review thread%s", unresolved, s))
	}
	if ci == "FAILURE" {
		reasons = append(reasons, "CI failing")
	}
	if len(reasons) > 0 {
		_, err := w.inbox.Add(ctx, row.ID, inbox.NeedsReview, strings.Join(reasons, "; "), keyReview)
		note(err)
	} else {
		note(w.inbox.ResolveKey(ctx, row.ID, keyReview))
	}
	if prState == "OPEN" && review == "APPROVED" && ci == "SUCCESS" {
		_, err := w.inbox.Add(ctx, row.ID, inbox.NeedsApproval, "Ready to merge", keyMerge)
		note(err)
	} else {
		note(w.inbox.ResolveKey(ctx, row.ID, keyMerge))
	}
	return errors.Join(errs...)
}

// addressPrompt is typed into the worker's session by AddressPrompt. A later slice moves it into the editable prompts.
const addressPrompt = "There are %d unresolved review threads and CI is %s on PR #%d (%s). " +
	"Use the pr-reviewer-responder subagent (or gh) to read every unresolved thread, address each (fix or reply with reasoning), " +
	"push, and resolve the threads you fixed. Summarise what you did."

// AddressPrompt is the request sent to a worker to address review comments and failing CI on its PR.
func AddressPrompt(t model.Task) string {
	ci := strings.ToLower(t.CIState)
	if ci == "" {
		ci = "unknown"
	}
	return fmt.Sprintf(addressPrompt, t.Unresolved, ci, t.PRNumber, t.PRURL)
}
