// Package tasks creates and lists work threads: th issue + git worktree + tmux session running claude.
package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/prompts"
	"github.com/iszlai/tools/coord/internal/store"
	"github.com/iszlai/tools/coord/internal/th"
	"github.com/iszlai/tools/coord/internal/vault"
)

const label = "coord"

// Service is the backend the UI calls.
type Service struct {
	cfg config.Config
	th  th.Client
	db  *store.Store
	// respawning holds the ids of tasks with a Respawn call in progress.
	respawning sync.Map
}

// New prepares the data dir (board, .gitignore, coord.db) and returns a Service.
func New(cfg config.Config) (*Service, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	board := filepath.Join(cfg.DataDir, ".taskhound.yaml")
	client := th.Client{Bin: cfg.ThBin, Board: board}
	if _, err := os.Stat(board); errors.Is(err, os.ErrNotExist) {
		if err := client.Init(context.Background(), cfg.DataDir); err != nil {
			return nil, err
		}
	}
	if err := ensureIgnored(filepath.Join(cfg.DataDir, ".gitignore"), "worktrees/", "coord.db*", ".taskhound.yaml.lock"); err != nil {
		return nil, err
	}
	dbPath := cfg.DBPath
	if dbPath == "" {
		dbPath = filepath.Join(cfg.DataDir, "coord.db")
	}
	db, err := store.Open(dbPath)
	if err != nil {
		return nil, err
	}
	return &Service{cfg: cfg, th: client, db: db}, nil
}

// Close releases the database.
func (s *Service) Close() error { return s.db.Close() }

// Store and Config give feature packages (inbox, PR watcher, respawn, ...) the shared state.
func (s *Service) Store() *store.Store   { return s.db }
func (s *Service) Config() config.Config { return s.cfg }

func ensureIgnored(path string, lines ...string) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	have := strings.Split(string(b), "\n")
	var add []string
	for _, l := range lines {
		if !slices.Contains(have, l) {
			add = append(add, l)
		}
	}
	if len(add) == 0 {
		return nil
	}
	out := string(b)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return os.WriteFile(path, []byte(out+strings.Join(add, "\n")+"\n"), 0o644)
}

// run executes a command, returning trimmed stdout; stderr is included in errors.
func run(ctx context.Context, dir string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(out.String()), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func (s *Service) tmux(ctx context.Context, args ...string) (string, error) {
	return run(ctx, "", s.cfg.TmuxBin, s.cfg.TmuxArgs(args...)...)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(title string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		s = "task"
	}
	return s
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func defaultBase(ctx context.Context, repo string) string {
	if ref, err := run(ctx, repo, "git", "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && ref != "" {
		return ref
	}
	if cur, err := run(ctx, repo, "git", "branch", "--show-current"); err == nil && cur != "" {
		return cur
	}
	return "HEAD"
}

// Create makes the th issue, worktree, boot files and tmux session for a new task.
func (s *Service) Create(ctx context.Context, in model.NewTaskInput) (t model.Task, err error) {
	if strings.TrimSpace(in.Title) == "" {
		return model.Task{}, errors.New("title is required")
	}
	if in.RepoPath == "" {
		return model.Task{}, errors.New("repo path is required")
	}
	repo, gerr := run(ctx, in.RepoPath, "git", "rev-parse", "--show-toplevel")
	if gerr != nil {
		return model.Task{}, fmt.Errorf("repo path %q is not a git repository: %w", in.RepoPath, gerr)
	}
	base := in.BaseBranch
	if base == "" {
		base = defaultBase(ctx, repo)
	}

	issue, err := s.th.Add(ctx, in.Title, in.Prompt, "doing", label)
	if err != nil {
		return model.Task{}, err
	}
	id := issue.ID
	var cleanups []func(context.Context)
	defer func() {
		if err == nil {
			return
		}
		cctx := context.WithoutCancel(ctx)
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i](cctx)
		}
		_ = s.th.Comment(cctx, id, "coord: task creation failed: "+err.Error())
		_ = s.th.SetStatus(cctx, id, "todo")
		err = fmt.Errorf("create task %s: %w", id, err)
	}()

	slug := slugify(in.Title)
	branch := "coord/" + strings.ToLower(id) + "-" + slug
	worktree := filepath.Join(s.cfg.WorktreeRoot, filepath.Base(repo), id+"-"+slug)
	if err = os.MkdirAll(filepath.Dir(worktree), 0o755); err != nil {
		return model.Task{}, err
	}
	if _, err = run(ctx, repo, "git", "worktree", "add", "-b", branch, worktree, base); err != nil {
		return model.Task{}, err
	}
	cleanups = append(cleanups, func(c context.Context) {
		_, _ = run(c, repo, "git", "worktree", "remove", "--force", worktree)
		_, _ = run(c, repo, "git", "branch", "-D", branch)
	})

	taskDir := filepath.Join(s.cfg.DataDir, "tasks", id)
	if err = os.MkdirAll(taskDir, 0o755); err != nil {
		return model.Task{}, err
	}
	cleanups = append(cleanups, func(context.Context) { _ = os.RemoveAll(taskDir) })
	bootPath := filepath.Join(taskDir, "boot.md")
	handoff := filepath.Join(taskDir, "handoff.md")
	boot, err := prompts.Boot(s.cfg.DataDir, prompts.BootData{
		ID: id, Title: in.Title, Prompt: in.Prompt, Repo: repo, Branch: branch,
		Worktree: worktree, DataDir: s.cfg.DataDir, HandoffPath: handoff,
		VaultContext: vault.Related(s.cfg.VaultDir, in.Title, in.Prompt),
	})
	if err != nil {
		return model.Task{}, err
	}
	if err = os.WriteFile(bootPath, []byte(boot), 0o644); err != nil {
		return model.Task{}, err
	}
	hand := fmt.Sprintf("# Handoff %s: %s\n\n## Goal\n\n%s\n\n## State\n\nNot started.\n\n## Decisions\n\n(none yet)\n\n## Next step\n\n(to be filled in)\n\n## Open questions\n\n(none yet)\n", id, in.Title, in.Prompt)
	if err = os.WriteFile(handoff, []byte(hand), 0o644); err != nil {
		return model.Task{}, err
	}

	session := "coord-" + id
	sessionID, err := s.Launch(ctx, LaunchSpec{TaskID: id, Session: session, Worktree: worktree, PromptPath: bootPath})
	if err != nil {
		return model.Task{}, err
	}
	cleanups = append(cleanups, func(c context.Context) { _, _ = s.tmux(c, "kill-session", "-t", "="+session) })

	row := store.Row{
		ID: id, RepoPath: repo, Branch: branch, Worktree: worktree, TmuxSession: session,
		Stage: "working", CreatedAt: time.Now().UTC().Format(time.RFC3339), ClaudeSessionID: sessionID,
		ParentID: in.ParentID,
	}
	if err = s.db.InsertTask(ctx, row); err != nil {
		return model.Task{}, err
	}
	if in.ParentID != "" {
		_ = s.th.Comment(ctx, id, "forked from "+in.ParentID)
	}
	return toTask(issue, row, true), nil
}

// withBusy marks a task whose Respawn is still running.
func (s *Service) withBusy(t model.Task) model.Task {
	_, t.Respawning = s.respawning.Load(t.ID)
	return t
}

func toTask(is th.Issue, r store.Row, live bool) model.Task {
	return model.Task{
		ID: r.ID, Title: is.Title, Status: is.Status, Stage: r.Stage, RepoPath: r.RepoPath,
		Repo: filepath.Base(r.RepoPath), Branch: r.Branch, Worktree: r.Worktree,
		TmuxSession: r.TmuxSession, SessionLive: live, PRURL: r.PRURL, LinearID: r.LinearID,
		LinearURL: r.LinearURL, CreatedAt: r.CreatedAt,
		State: r.State, StateAt: r.StateAt, ClaudeSessionID: r.ClaudeSessionID, ParentID: r.ParentID,
		PRNumber: r.PRNumber, PRState: r.PRState, CIState: r.CIState, ReviewState: r.ReviewState,
		Unresolved: r.Unresolved, DeployPRURL: r.DeployPRURL, MergeState: r.MergeState,
	}
}

func (s *Service) liveSessions(ctx context.Context) map[string]bool {
	live := map[string]bool{}
	out, err := s.tmux(ctx, "list-sessions", "-F", "#{session_name}")
	if err != nil { // no server running means no sessions
		return live
	}
	for _, n := range strings.Fields(out) {
		live[n] = true
	}
	return live
}

// List returns coord tasks, not-done first, newest first.
func (s *Service) List(ctx context.Context) ([]model.Task, error) {
	issues, err := s.th.List(ctx, label)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.List(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]store.Row, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	live := s.liveSessions(ctx)
	var out []model.Task
	for _, is := range issues {
		if r, ok := byID[is.ID]; ok {
			out = append(out, s.withBusy(toTask(is, r, live[r.TmuxSession])))
		}
	}
	slices.SortFunc(out, func(a, b model.Task) int {
		if ad, bd := a.Status == "done", b.Status == "done"; ad != bd {
			if ad {
				return 1
			}
			return -1
		}
		if c := strings.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
			return c
		}
		return idNum(b.ID) - idNum(a.ID)
	})
	return out, nil
}

func idNum(id string) int {
	_, n, _ := strings.Cut(id, "-")
	v, _ := strconv.Atoi(n)
	return v
}

// Get returns one task.
func (s *Service) Get(ctx context.Context, id string) (model.Task, error) {
	r, err := s.db.Get(ctx, id)
	if err != nil {
		return model.Task{}, fmt.Errorf("task %s: %w", id, err)
	}
	issues, err := s.th.List(ctx, label)
	if err != nil {
		return model.Task{}, err
	}
	for _, is := range issues {
		if is.ID == id {
			return s.withBusy(toTask(is, r, s.liveSessions(ctx)[r.TmuxSession])), nil
		}
	}
	return model.Task{}, fmt.Errorf("task %s: not on the board", id)
}
