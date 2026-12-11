// Package model holds the types shared by the backend services and the UI bindings.
package model

// Task is one work thread: a th issue plus the session/worktree metadata coord keeps in coord.db.
type Task struct {
	ID          string `json:"id"` // th id, e.g. "TH-12"
	Title       string `json:"title"`
	Status      string `json:"status"`   // th status: todo|doing|done
	Stage       string `json:"stage"`    // lifecycle stage: working|pr-open|in-review|...
	RepoPath    string `json:"repoPath"` // main checkout the worktree was made from
	Repo        string `json:"repo"`     // basename of RepoPath
	Branch      string `json:"branch"`
	Worktree    string `json:"worktree"`
	TmuxSession string `json:"tmuxSession"` // "coord-TH-12"
	SessionLive bool   `json:"sessionLive"` // tmux session currently exists
	PRURL       string `json:"prUrl"`
	LinearID    string `json:"linearId"`
	LinearURL   string `json:"linearUrl"`
	CreatedAt   string `json:"createdAt"` // RFC3339

	// Session state from Claude Code hooks (S2): working|waiting|idle|"" (unknown).
	State           string `json:"state"`
	StateAt         string `json:"stateAt"`
	ClaudeSessionID string `json:"claudeSessionId"`
	Respawning      bool   `json:"respawning"` // a Respawn call is in progress (in memory, not stored)
	ParentID        string `json:"parentId"`   // forked from (S7)

	// PR tracking (S5).
	PRNumber    int    `json:"prNumber"`
	PRState     string `json:"prState"`     // OPEN|MERGED|CLOSED|""
	CIState     string `json:"ciState"`     // SUCCESS|FAILURE|PENDING|""
	ReviewState string `json:"reviewState"` // APPROVED|CHANGES_REQUESTED|REVIEW_REQUIRED|""
	Unresolved  int    `json:"unresolved"`  // unresolved review threads
	DeployPRURL string `json:"deployPrUrl"` // S8
	MergeState  string `json:"mergeState"`  // GitHub mergeStateStatus; DIRTY = conflicts
}

// InboxItem is one "waiting on me" entry.
type InboxItem struct {
	ID         int64  `json:"id"`
	TaskID     string `json:"taskId"`
	TaskTitle  string `json:"taskTitle"`
	Kind       string `json:"kind"` // needs-answer|needs-review|needs-post|needs-approval|needs-deploy|needs-verify|message
	Detail     string `json:"detail"`
	CreatedAt  string `json:"createdAt"`
	ResolvedAt string `json:"resolvedAt"`
}

// NewTaskInput is what the "New task" dialog submits.
type NewTaskInput struct {
	Title      string `json:"title"`
	Prompt     string `json:"prompt"`
	RepoPath   string `json:"repoPath"`
	BaseBranch string `json:"baseBranch"` // empty = repo's current default branch
	ParentID   string `json:"parentId"`   // set when forked from another task (S7)
}
