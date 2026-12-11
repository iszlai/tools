package th

import (
	"context"
	"encoding/json"
	"fmt"
)

// Comment is one th issue comment.
type Comment struct {
	At     string `json:"at"`
	Author string `json:"author"`
	Body   string `json:"body"`
}

// Detail is a th issue with its dependency edges and comments (th show/list --json).
type Detail struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	BlockedBy []string  `json:"blocked_by"`
	Blocks    []string  `json:"blocks"`
	Comments  []Comment `json:"comments"`
}

// Show returns one issue with edges and comments.
func (c Client) Show(ctx context.Context, id string) (Detail, error) {
	out, err := c.run(ctx, "show", "-json", "-f", c.Board, id)
	if err != nil {
		return Detail{}, err
	}
	var d Detail
	if err := json.Unmarshal(out, &d); err != nil || d.ID == "" {
		return Detail{}, fmt.Errorf("th show %s: unexpected output", id)
	}
	return d, nil
}

// ListDetail returns issues carrying label (all if empty) including their edges.
func (c Client) ListDetail(ctx context.Context, label string) ([]Detail, error) {
	args := []string{"list", "-json", "-f", c.Board}
	if label != "" {
		args = append(args, "-label", label)
	}
	out, err := c.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var ds []Detail
	if err := json.Unmarshal(out, &ds); err != nil {
		return nil, fmt.Errorf("th list: parse: %w", err)
	}
	return ds, nil
}

// AddBlockedBy makes id wait on blocker.
func (c Client) AddBlockedBy(ctx context.Context, id, blocker string) error {
	_, err := c.run(ctx, "update", "-f", c.Board, "-add-blocked-by", blocker, id)
	return err
}

// LogIssue returns the captain's-log entries naming id, as th prints them.
func (c Client) LogIssue(ctx context.Context, id string) (string, error) {
	out, err := c.run(ctx, "log", "issue", "-f", c.Board, id)
	return string(out), err
}
