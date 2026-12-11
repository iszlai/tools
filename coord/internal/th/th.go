// Package th is a thin wrapper around the taskhound (th) CLI.
package th

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// Issue is the subset of a th issue coord reads.
type Issue struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Labels      []string `json:"labels"`
}

// Client runs th against one board file.
type Client struct {
	Bin   string // th binary
	Board string // path to .taskhound.yaml
}

func (c Client) run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Bin, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("th %s: %w: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// Add creates an issue and returns it.
func (c Client) Add(ctx context.Context, title, desc, status string, labels ...string) (Issue, error) {
	args := []string{"add", "-json", "-f", c.Board, "-status", status}
	for _, l := range labels {
		args = append(args, "-label", l)
	}
	if desc != "" {
		args = append(args, "-d", desc)
	}
	args = append(args, "--", title)
	out, err := c.run(ctx, args...)
	if err != nil {
		return Issue{}, err
	}
	var is Issue
	if err := json.Unmarshal(out, &is); err != nil || is.ID == "" {
		return Issue{}, fmt.Errorf("th add: unexpected output %q", strings.TrimSpace(string(out)))
	}
	return is, nil
}

// List returns issues carrying label (all issues if label is empty).
func (c Client) List(ctx context.Context, label string) ([]Issue, error) {
	args := []string{"list", "-json", "-f", c.Board}
	if label != "" {
		args = append(args, "-label", label)
	}
	out, err := c.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var is []Issue
	if err := json.Unmarshal(out, &is); err != nil {
		return nil, fmt.Errorf("th list: parse: %w", err)
	}
	return is, nil
}

// SetStatus changes an issue's status.
func (c Client) SetStatus(ctx context.Context, id, status string) error {
	_, err := c.run(ctx, "update", "-f", c.Board, "-status", status, id)
	return err
}

// Comment adds a comment to an issue.
func (c Client) Comment(ctx context.Context, id, text string) error {
	_, err := c.run(ctx, "comment", "-f", c.Board, id, text)
	return err
}

// Init creates a board in dir.
func (c Client) Init(ctx context.Context, dir string) error {
	cmd := exec.CommandContext(ctx, c.Bin, "init")
	cmd.Dir = dir
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("th init: %w: %s", err, strings.TrimSpace(errb.String()))
	}
	return nil
}
