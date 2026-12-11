package fork

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	showComments   = 5
	showCommentMax = 400
	showLogMax     = 3000
)

// Show renders a compact, deterministic summary of one task for another task (or a human) to read.
func (s *Service) Show(ctx context.Context, id string) (string, error) {
	t, err := s.tasks.Get(ctx, id)
	if err != nil {
		return "", err
	}
	all, err := s.tasks.List(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	line := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\n", k, v)
		}
	}
	fmt.Fprintf(&b, "# %s: %s\n", t.ID, t.Title)
	line("th status", t.Status)
	line("stage", t.Stage)
	line("state", t.State)
	line("repo", t.RepoPath)
	line("branch", t.Branch)
	if t.PRURL != "" {
		line("pr", fmt.Sprintf("%s (state %s, ci %s, review %s, %d unresolved)", t.PRURL, orDash(t.PRState), orDash(t.CIState), orDash(t.ReviewState), t.Unresolved))
	}
	line("linear", t.LinearID)
	line("parent", t.ParentID)
	var kids []string
	for _, c := range all {
		if c.ParentID == id {
			kids = append(kids, c.ID)
		}
	}
	line("children", strings.Join(kids, ", "))

	d, derr := s.th.Show(ctx, id)
	if derr == nil {
		line("blocked-by", strings.Join(d.BlockedBy, ", "))
		line("blocks", strings.Join(d.Blocks, ", "))
	}

	b.WriteString("\n## Handoff\n\n")
	if h, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "tasks", id, "handoff.md")); err == nil {
		b.WriteString(strings.TrimRight(string(h), "\n") + "\n")
	} else {
		b.WriteString("(no handoff.md)\n")
	}

	b.WriteString("\n## Recent comments\n\n")
	if derr != nil || len(d.Comments) == 0 {
		b.WriteString("(none)\n")
	} else {
		cs := d.Comments
		if len(cs) > showComments {
			cs = cs[len(cs)-showComments:]
		}
		for _, c := range cs {
			fmt.Fprintf(&b, "- %s %s: %s\n", c.At, c.Author, clip(c.Body, showCommentMax))
		}
	}

	b.WriteString("\n## Log entries\n\n")
	if lg, err := s.th.LogIssue(ctx, id); err != nil || strings.TrimSpace(lg) == "" {
		b.WriteString("(none)\n")
	} else {
		b.WriteString(clip(strings.TrimSpace(lg), showLogMax) + "\n")
	}
	return b.String(), nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(strings.ToValidUTF8(s[:n], "")) + " …[truncated]"
}
