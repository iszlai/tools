package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/tasks"
)

// Size caps that keep the brief short.
const (
	maxTasks   = 25
	maxPerKind = 5
	maxNext    = 5
	logLines   = 10
)

// Brief is `coord brief`: a compact, deterministic summary of open tasks, the inbox, `th next` and recent log entries.
func Brief(ctx context.Context, svc *tasks.Service) (string, error) {
	ts, err := svc.List(ctx)
	if err != nil {
		return "", err
	}
	var open []model.Task
	titles := map[string]string{}
	for _, t := range ts {
		titles[t.ID] = t.Title
		if t.Status != "done" {
			open = append(open, t)
		}
	}
	var b strings.Builder

	fmt.Fprintf(&b, "## Tasks (%d open)\n", len(open))
	for i, t := range open {
		if i == maxTasks {
			fmt.Fprintf(&b, "  +%d more\n", len(open)-maxTasks)
			break
		}
		b.WriteString(taskLine(t) + "\n")
	}

	items, err := inbox.New(svc.Store().DB()).Open(ctx)
	if err != nil {
		return "", err
	}
	byKind := map[string][]model.InboxItem{}
	for _, it := range items {
		byKind[it.Kind] = append(byKind[it.Kind], it)
	}
	kinds := make([]string, 0, len(byKind))
	for k := range byKind {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	fmt.Fprintf(&b, "\n## Inbox (%d open)\n", len(items))
	for _, k := range kinds {
		its := byKind[k]
		sort.Slice(its, func(i, j int) bool { return its[i].ID < its[j].ID })
		fmt.Fprintf(&b, "%s (%d):\n", k, len(its))
		for i, it := range its {
			if i == maxPerKind {
				fmt.Fprintf(&b, "  +%d more\n", len(its)-maxPerKind)
				break
			}
			fmt.Fprintf(&b, "  %s: %s\n", it.TaskID, clip(it.Detail, 100))
		}
	}

	cfg := svc.Config()
	board := filepath.Join(cfg.DataDir, ".taskhound.yaml")
	b.WriteString("\n## th next\n")
	b.WriteString(thNext(ctx, cfg.ThBin, board) + "\n")

	b.WriteString("\n## Recent log\n")
	b.WriteString(recentLog(ctx, cfg.ThBin, board, filepath.Join(cfg.DataDir, "captains-log.md")) + "\n")
	return b.String(), nil
}

func taskLine(t model.Task) string {
	parts := []string{t.ID, fmt.Sprintf("%q", clip(t.Title, 60)), "status=" + t.Status}
	if t.Stage != "" {
		parts = append(parts, "stage="+t.Stage)
	}
	if t.State != "" {
		parts = append(parts, "state="+t.State)
	}
	if !t.SessionLive {
		parts = append(parts, "session=down")
	}
	if t.PRNumber != 0 {
		pr := fmt.Sprintf("pr=#%d", t.PRNumber)
		if t.PRState != "" {
			pr += "/" + t.PRState
		}
		parts = append(parts, pr)
	}
	if t.Unresolved > 0 {
		parts = append(parts, fmt.Sprintf("unresolved=%d", t.Unresolved))
	}
	if t.LinearID != "" {
		parts = append(parts, "linear="+t.LinearID)
	}
	return "- " + strings.Join(parts, " ")
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func thNext(ctx context.Context, bin, board string) string {
	out, err := exec.CommandContext(ctx, bin, "next", "-json", "-f", board, "-n", fmt.Sprint(maxNext)).Output()
	if err != nil {
		return "(unavailable)"
	}
	var is []struct{ ID, Title string }
	if err := json.Unmarshal(out, &is); err != nil {
		return "(unavailable)"
	}
	if len(is) == 0 {
		return "(nothing ready)"
	}
	lines := make([]string, len(is))
	for i, it := range is {
		lines[i] = fmt.Sprintf("- %s %s", it.ID, clip(it.Title, 70))
	}
	return strings.Join(lines, "\n")
}

// recentLog returns the last logLines captain's-log headings (`th log ls`, header dropped).
func recentLog(ctx context.Context, bin, board, logPath string) string {
	cmd := exec.CommandContext(ctx, bin, "log", "ls", "-f", board, "-log", logPath)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "(no log)"
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) > 0 && strings.HasPrefix(lines[0], "LINE") {
		lines = lines[1:]
	}
	if len(lines) == 0 {
		return "(no entries)"
	}
	if len(lines) > logLines {
		lines = lines[len(lines)-logLines:]
	}
	for i, l := range lines { // drop th's line-number column: "5     2026-12-11  Title"
		lines[i] = "- " + strings.TrimSpace(strings.TrimLeft(l, "0123456789"))
	}
	return strings.Join(lines, "\n")
}
