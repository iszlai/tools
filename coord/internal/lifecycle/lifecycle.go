// Package lifecycle drives the end of a task's life (S8): merge the PR, offer the deploy, follow the
// deploy PRs and send the verification prompt. Merge and deploy always happen on the user's click:
// StartDeploy only types the command line into a terminal window, it never presses Enter.
package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/posts"
	"github.com/iszlai/tools/coord/internal/prompts"
	"github.com/iszlai/tools/coord/internal/store"
)

// Interval is how often the background loop runs Tick.
const Interval = 20 * time.Second

// Window names inside a task's tmux session.
const (
	ClaudeWindow = "claude"
	DeployWindow = "deploy"
)

// Dedupe keys of the inbox items this package owns (merge belongs to prwatch, post-deploy is rendered by S6).
const (
	keyMerge  = "merge"
	keyDeploy = "deploy"
	keyPost   = "post-deploy"
	keyVerify = "verify"
)

// Tasks is the part of the tasks service lifecycle needs.
type Tasks interface {
	List(ctx context.Context) ([]model.Task, error)
	Get(ctx context.Context, id string) (model.Task, error)
	Store() *store.Store
	SendToSession(ctx context.Context, session, text string) error
}

// Rechecker refreshes a task's PR data right away (prwatch.Watcher).
type Rechecker interface {
	CheckNow(ctx context.Context, id string) (model.Task, error)
}

// Service is the S8 backend.
type Service struct {
	tasks Tasks
	cfg   config.Config
	inbox *inbox.Inbox
	log   *slog.Logger

	// Method is the gh merge method: squash|merge|rebase ($COORD_MERGE_METHOD, default squash).
	Method string
	// Shell is the interactive shell the deploy window runs; it must load whatever COORD_DEPLOY_CMD needs (shell functions, PATH).
	// Tests replace it.
	Shell []string
	// PRs, if set, is asked to re-check the PR after a merge.
	PRs Rechecker
}

// New builds a Service.
func New(t Tasks, cfg config.Config) *Service {
	m := os.Getenv("COORD_MERGE_METHOD")
	if !slices.Contains([]string{"squash", "merge", "rebase"}, m) {
		m = "squash"
	}
	return &Service{
		tasks: t, cfg: cfg, inbox: inbox.New(t.Store().DB()), log: slog.Default().With("component", "lifecycle"),
		Method: m, Shell: []string{"zsh", "-il"},
	}
}

// Run ticks now and then every Interval until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.Tick(ctx)
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Tick(ctx)
		}
	}
}

// ---- process helpers ----

func (s *Service) exec(ctx context.Context, dir, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), errors.New(msg)
	}
	return out.String(), nil
}

func (s *Service) tmux(ctx context.Context, args ...string) (string, error) {
	out, err := s.exec(ctx, "", s.cfg.TmuxBin, s.cfg.TmuxArgs(args...)...)
	if err != nil {
		return out, fmt.Errorf("tmux %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

func (s *Service) gh(ctx context.Context, dir string, args ...string) (string, error) {
	return s.exec(ctx, dir, s.cfg.GhBin, args...)
}

func (s *Service) hasEvent(ctx context.Context, id, kind string) bool {
	var n int
	_ = s.tasks.Store().DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM events WHERE task_id=? AND kind=?`, id, kind).Scan(&n)
	return n > 0
}

func dirOf(t model.Task) string {
	if st, err := os.Stat(t.Worktree); err == nil && st.IsDir() {
		return t.Worktree
	}
	return t.RepoPath
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

var safeWord = regexp.MustCompile(`^[A-Za-z0-9._/@:+-]+$`)

func word(s string) string {
	if safeWord.MatchString(s) {
		return s
	}
	return shq(s)
}

// ---- merge ----

// Merge merges the task's PR with gh using the configured method. gh's own message is returned when
// GitHub refuses (branch protection, missing approvals, ...).
func (s *Service) Merge(ctx context.Context, id string) error {
	t, err := s.tasks.Get(ctx, id)
	if err != nil {
		return err
	}
	if t.PRNumber == 0 {
		return fmt.Errorf("task %s has no PR yet", id)
	}
	if _, err := s.gh(ctx, dirOf(t), "pr", "merge", fmt.Sprint(t.PRNumber), "--"+s.Method); err != nil {
		return fmt.Errorf("merge PR #%d: %w", t.PRNumber, err)
	}
	st := s.tasks.Store()
	_ = st.Update(ctx, id, map[string]any{"stage": "merged", "pr_state": "MERGED"})
	_ = st.AddEvent(ctx, id, "merged", fmt.Sprintf("PR #%d (%s)", t.PRNumber, s.Method))
	_ = s.inbox.ResolveKey(ctx, id, keyMerge)
	if s.PRs != nil {
		_, _ = s.PRs.CheckNow(ctx, id) // never moves the stage backwards
	}
	return nil
}

// ---- tmux windows ----

type window struct{ index, name string }

func (s *Service) windows(ctx context.Context, session string) ([]window, error) {
	out, err := s.tmux(ctx, "list-windows", "-t", "="+session+":", "-F", "#{window_index}\t#{window_name}")
	if err != nil {
		return nil, err
	}
	var ws []window
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if i, n, ok := strings.Cut(l, "\t"); ok {
			ws = append(ws, window{i, n})
		}
	}
	return ws, nil
}

// ensureClaudeName names the session's first window "claude" if no window has that name yet.
func (s *Service) ensureClaudeName(ctx context.Context, session string) error {
	ws, err := s.windows(ctx, session)
	if err != nil {
		return err
	}
	for _, w := range ws {
		if w.name == ClaudeWindow {
			return nil
		}
	}
	for _, w := range ws {
		if w.name != DeployWindow {
			_, err := s.tmux(ctx, "rename-window", "-t", "="+session+":"+w.index, ClaudeWindow)
			return err
		}
	}
	return nil
}

var windowName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ShowWindow brings the named window ("claude" or "deploy") to the front of the session, which is
// what the app's terminal shows.
func (s *Service) ShowWindow(ctx context.Context, id, name string) error {
	t, err := s.tasks.Get(ctx, id)
	if err != nil {
		return err
	}
	if !windowName.MatchString(name) {
		return fmt.Errorf("invalid window name %q", name)
	}
	if err := s.ensureClaudeName(ctx, t.TmuxSession); err != nil {
		return err
	}
	_, err = s.tmux(ctx, "select-window", "-t", "="+t.TmuxSession+":"+name)
	return err
}

func (s *Service) paneCommand(ctx context.Context, session string) string {
	out, err := s.tmux(ctx, "display-message", "-p", "-t", "="+session+":"+DeployWindow, "#{pane_current_command}")
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(out), "-")
}

func (s *Service) deployWindowExists(ctx context.Context, session string) bool {
	ws, err := s.windows(ctx, session)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(ws, func(w window) bool { return w.name == DeployWindow })
}

// ---- deploy ----

func (s *Service) defaultBranch(ctx context.Context, repo string) string {
	out, err := s.exec(ctx, repo, "git", "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	if b := strings.TrimPrefix(strings.TrimSpace(out), "origin/"); err == nil && b != "" {
		return b
	}
	return "main"
}

// DeployLine is the command line StartDeploy types (without Enter): update the default branch, then
// run deployCmd (COORD_DEPLOY_CMD) with {linear} replaced by the task's Linear id.
func DeployLine(branch, linearID, deployCmd string) string {
	line := "git switch " + word(branch) + " && git pull --ff-only"
	if deployCmd = strings.TrimSpace(deployCmd); deployCmd != "" {
		id := ""
		if linearID != "" {
			id = word(linearID)
		}
		line += " && " + strings.TrimSpace(strings.ReplaceAll(deployCmd, "{linear}", id))
	}
	return line
}

// StartDeploy opens (or reuses) the deploy window in the task's session, types the deploy command
// line WITHOUT pressing Enter and shows that window. The user reviews the line and runs it.
func (s *Service) StartDeploy(ctx context.Context, id string) error {
	t, err := s.tasks.Get(ctx, id)
	if err != nil {
		return err
	}
	if t.TmuxSession == "" || !t.SessionLive {
		return fmt.Errorf("task %s has no live tmux session", id)
	}
	sess := t.TmuxSession
	if err := s.ensureClaudeName(ctx, sess); err != nil {
		return err
	}
	target := "=" + sess + ":" + DeployWindow
	if s.deployWindowExists(ctx, sess) {
		if cur, sh := s.paneCommand(ctx, sess), baseName(s.Shell[0]); cur != "" && cur != sh {
			return fmt.Errorf("the deploy window is busy running %q; wait for it to finish", cur)
		}
		if _, err := s.tmux(ctx, "send-keys", "-t", target, "C-u"); err != nil { // drop any half-typed line
			return err
		}
	} else {
		words := make([]string, len(s.Shell))
		for i, w := range s.Shell {
			words[i] = shq(w)
		}
		if _, err := s.tmux(ctx, "new-window", "-t", "="+sess+":", "-n", DeployWindow, "-c", t.RepoPath, strings.Join(words, " ")); err != nil {
			return err
		}
	}
	line := DeployLine(s.defaultBranch(ctx, t.RepoPath), t.LinearID, s.cfg.DeployCmd)
	if _, err := s.tmux(ctx, "send-keys", "-t", target, "-l", line); err != nil {
		return err
	}
	if _, err := s.tmux(ctx, "select-window", "-t", target); err != nil {
		return err
	}
	st := s.tasks.Store()
	_ = st.AddEvent(ctx, id, "deploy-started", line)
	_ = s.inbox.ResolveKey(ctx, id, keyDeploy)
	return nil
}

func baseName(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	return p
}

// ---- tick: raise deploy, detect deploy PRs, follow them ----

var prURL = regexp.MustCompile(`https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/pull/\d+`)

// ExtractPRURLs returns the distinct pull request URLs in text, in order, minus exclude.
func ExtractPRURLs(text, exclude string) []string {
	var out []string
	for _, u := range prURL.FindAllString(text, -1) {
		if u != exclude && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

func splitURLs(s string) []string {
	var out []string
	for _, u := range strings.Split(s, ",") {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, u)
		}
	}
	return out
}

func (s *Service) capture(ctx context.Context, session string) (string, error) {
	return s.tmux(ctx, "capture-pane", "-p", "-J", "-S", "-3000", "-t", "="+session+":"+DeployWindow)
}

// Tick runs one pass over all tasks. Problems are logged, never fatal.
func (s *Service) Tick(ctx context.Context) {
	ts, err := s.tasks.List(ctx)
	if err != nil {
		s.log.Warn("list tasks", "err", err)
		return
	}
	for _, t := range ts {
		if err := s.reconcile(ctx, t); err != nil {
			s.log.Warn("lifecycle reconcile", "task", t.ID, "err", err)
		}
		if t.Status == "done" || t.Stage == "done" {
			continue
		}
		if err := s.tickTask(ctx, t); err != nil {
			s.log.Warn("lifecycle tick", "task", t.ID, "err", err)
		}
	}
}

// taskStages is the forward order of task stages; reconcile uses it to tell what a task is past.
var taskStages = []string{"working", "pr-open", "in-review", "approved", "merged", "deploy-pr", "deployed", "verifying", "done"}

func stageAtLeast(stage, min string) bool {
	si, mi := -1, -1
	for i, s := range taskStages {
		if s == stage {
			si = i
		}
		if s == min {
			mi = i
		}
	}
	return si >= 0 && si >= mi
}

// reconcile resolves inbox items the task has moved past, including end-of-turn asks
// ("turn" items): everything once it is done, review/approval/merge/review-post items once
// merged, deploy items once deployed. Changes made outside coord (th, GitHub) are picked up
// on the next tick.
func (s *Service) reconcile(ctx context.Context, t model.Task) error {
	if t.Status == "done" || t.Stage == "done" {
		return s.inbox.ResolveKinds(ctx, t.ID)
	}
	var errs []error
	if stageAtLeast(t.Stage, "merged") {
		errs = append(errs, s.inbox.ResolveKinds(ctx, t.ID, inbox.NeedsReview, inbox.NeedsApproval),
			s.inbox.ResolveKey(ctx, t.ID, posts.KeyReview))
	}
	if stageAtLeast(t.Stage, "deployed") {
		errs = append(errs, s.inbox.ResolveKinds(ctx, t.ID, inbox.NeedsDeploy))
	}
	return errors.Join(errs...)
}

func (s *Service) tickTask(ctx context.Context, t model.Task) error {
	switch t.Stage {
	case "merged":
		if !s.hasEvent(ctx, t.ID, "deploy-started") {
			if _, err := s.inbox.Add(ctx, t.ID, inbox.NeedsDeploy,
				fmt.Sprintf("Deploy %s (merged PR #%d)", t.Repo, t.PRNumber), keyDeploy); err != nil {
				return err
			}
		}
		return s.detect(ctx, t)
	case "deploy-pr":
		if err := s.detect(ctx, t); err != nil {
			return err
		}
		return s.follow(ctx, t.ID)
	}
	return nil
}

// detect finds deploy PR URLs in the deploy window and records new ones.
func (s *Service) detect(ctx context.Context, t model.Task) error {
	if !s.deployWindowExists(ctx, t.TmuxSession) {
		return nil
	}
	pane, err := s.capture(ctx, t.TmuxSession)
	if err != nil {
		return err
	}
	have := splitURLs(t.DeployPRURL)
	all := slices.Clone(have)
	for _, u := range ExtractPRURLs(pane, t.PRURL) {
		if !slices.Contains(all, u) {
			all = append(all, u)
		}
	}
	if len(all) == len(have) {
		return nil
	}
	st := s.tasks.Store()
	if err := st.Update(ctx, t.ID, map[string]any{"deploy_pr_url": strings.Join(all, ","), "stage": "deploy-pr"}); err != nil {
		return err
	}
	_ = st.AddEvent(ctx, t.ID, "deploy-pr", strings.Join(all[len(have):], ","))
	detail := "Post deploy PR"
	if len(all) > 1 {
		detail = fmt.Sprintf("Post %d deploy PRs", len(all))
	}
	_, err = s.inbox.Add(ctx, t.ID, inbox.NeedsPost, detail, keyPost)
	return err
}

// follow marks the task deployed once every deploy PR is merged and the deploy command has finished.
func (s *Service) follow(ctx context.Context, id string) error {
	t, err := s.tasks.Get(ctx, id)
	if err != nil {
		return err
	}
	urls := splitURLs(t.DeployPRURL)
	if len(urls) == 0 {
		return nil
	}
	for _, u := range urls {
		out, err := s.gh(ctx, dirOf(t), "pr", "view", u, "--json", "state,reviewDecision,mergedAt")
		if err != nil {
			return err
		}
		var v struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			return fmt.Errorf("parse pr view %s: %w", u, err)
		}
		if !strings.EqualFold(v.State, "MERGED") {
			return nil
		}
	}
	// A deploy command may open the PR of the next stage after the previous one merged; wait until it has returned to the prompt.
	if s.deployWindowExists(ctx, t.TmuxSession) {
		if cur := s.paneCommand(ctx, t.TmuxSession); cur != "" && cur != baseName(s.Shell[0]) {
			return nil
		}
	}
	st := s.tasks.Store()
	if err := st.Update(ctx, id, map[string]any{"stage": "deployed"}); err != nil {
		return err
	}
	_ = st.AddEvent(ctx, id, "deployed", t.DeployPRURL)
	_, err = s.inbox.Add(ctx, id, inbox.NeedsVerify, "Verify the deploy", keyVerify)
	return err
}

// ---- verify ----

var stageOrder = []string{"unstable", "staging", "sandbox", "live"}

// DetectEnv returns the furthest of unstable/staging/sandbox/live named in text, or def.
func DetectEnv(text, def string) string {
	best := -1
	low := strings.ToLower(text)
	for i, e := range stageOrder {
		if regexp.MustCompile(`(^|[^a-z])` + e + `([^a-z]|$)`).MatchString(low) {
			best = i
		}
	}
	if best < 0 {
		return def
	}
	return stageOrder[best]
}

// Verify sends the verification prompt to the claude window and moves the task to "verifying".
func (s *Service) Verify(ctx context.Context, id string) error {
	t, err := s.tasks.Get(ctx, id)
	if err != nil {
		return err
	}
	env := DetectEnv(t.DeployPRURL, "") // the deploy PR urls are the more reliable source
	if env == "" && s.deployWindowExists(ctx, t.TmuxSession) {
		if pane, err := s.capture(ctx, t.TmuxSession); err == nil {
			env = DetectEnv(pane, "")
		}
	}
	if env == "" {
		env = "live"
	}
	msg, err := prompts.Render(s.cfg.DataDir, "verify.md.tmpl", prompts.VerifyData{ID: t.ID, Title: t.Title, Env: env})
	if err != nil {
		return err
	}
	if err := s.ShowWindow(ctx, id, ClaudeWindow); err != nil {
		return err
	}
	if err := s.tasks.SendToSession(ctx, t.TmuxSession, msg); err != nil {
		return err
	}
	st := s.tasks.Store()
	if err := st.Update(ctx, id, map[string]any{"stage": "verifying"}); err != nil {
		return err
	}
	_ = st.AddEvent(ctx, id, "verify-sent", env)
	return s.inbox.ResolveKey(ctx, id, keyVerify)
}
