package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/fork"
	"github.com/iszlai/tools/coord/internal/tasks"
)

func init() {
	Register(Command{
		Name:  "fork",
		Usage: `fork "<title>" -d "<prompt>" [--repo <path>] [--relation none|parent-waits|after-parent] [--parent <id>]: child task with its own worktree and session`,
		Run:   func(cfg config.Config, args []string) int { return runFork(cfg, args, os.Getenv("COORD_TASK")) },
	})
	Register(Command{
		Name:  "show",
		Usage: "show <id>: another task's stage, PR, edges, handoff, comments and log entries",
		Run:   runShow,
	})
	Register(Command{
		Name:  "msg",
		Usage: `msg <id> "<text>": queue a message, typed into that task's session once it is idle`,
		Run:   func(cfg config.Config, args []string) int { return runMsg(cfg, args, os.Getenv("COORD_TASK")) },
	})
}

// parseFork splits `"<title>" -d x --repo y ...`; flags may appear before or after the title.
func parseFork(args []string, parent string) (fork.Input, error) {
	in := fork.Input{ParentID: parent}
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		flag := strings.HasPrefix(a, "-") && len(a) > 1
		if !flag {
			pos = append(pos, a)
			continue
		}
		var dst *string
		switch strings.TrimLeft(name, "-") {
		case "d", "desc", "prompt":
			dst = &in.Prompt
		case "repo":
			dst = &in.RepoPath
		case "relation":
			dst = &in.Relation
		case "parent":
			dst = &in.ParentID
		default:
			return in, fmt.Errorf("unknown flag %s", name)
		}
		if !hasVal {
			if i+1 >= len(args) {
				return in, fmt.Errorf("flag %s needs a value", name)
			}
			i++
			val = args[i]
		}
		*dst = val
	}
	if len(pos) != 1 {
		return in, fmt.Errorf(`want exactly one title argument, got %d`, len(pos))
	}
	in.Title = pos[0]
	return in, nil
}

func runFork(cfg config.Config, args []string, parent string) int {
	in, err := parseFork(args, parent)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord fork:", err)
		fmt.Fprintln(os.Stderr, `usage: coord fork "<title>" -d "<prompt>" [--repo <path>] [--relation none|parent-waits|after-parent] [--parent <id>]`)
		return 2
	}
	svc, err := tasks.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord fork:", err)
		return 1
	}
	defer svc.Close()
	t, err := fork.New(svc).Fork(context.Background(), in)
	if t.ID != "" {
		fmt.Printf("%s session=%s\n", t.ID, t.TmuxSession)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord fork:", err)
		return 1
	}
	return 0
}

func runShow(cfg config.Config, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: coord show <id>")
		return 2
	}
	svc, err := tasks.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord show:", err)
		return 1
	}
	defer svc.Close()
	out, err := fork.New(svc).Show(context.Background(), args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord show:", err)
		return 1
	}
	fmt.Print(out)
	return 0
}

func runMsg(cfg config.Config, args []string, from string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, `usage: coord msg <id> "<text>"`)
		return 2
	}
	svc, err := tasks.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord msg:", err)
		return 1
	}
	defer svc.Close()
	if _, err := fork.New(svc).Send(context.Background(), from, args[0], strings.Join(args[1:], " ")); err != nil {
		fmt.Fprintln(os.Stderr, "coord msg:", err)
		return 1
	}
	fmt.Printf("queued for %s (delivered when its session is idle)\n", args[0])
	return 0
}
