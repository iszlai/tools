package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/model"
	"github.com/iszlai/tools/coord/internal/tasks"
)

const newUsage = `new "<title>" -d "<prompt>" --repo <path> [--base <branch>]: new task, like the UI's New task; prints the id`

func init() {
	Register(Command{Name: "new", Usage: newUsage, Run: runNew})
}

// parseNew splits `"<title>" -d x --repo y [--base z]`; flags may appear before or after the title.
func parseNew(args []string) (model.NewTaskInput, error) {
	var in model.NewTaskInput
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || len(a) == 1 {
			pos = append(pos, a)
			continue
		}
		name, val, hasVal := strings.Cut(a, "=")
		var dst *string
		switch strings.TrimLeft(name, "-") {
		case "d", "desc", "prompt":
			dst = &in.Prompt
		case "repo":
			dst = &in.RepoPath
		case "base":
			dst = &in.BaseBranch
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
		return in, fmt.Errorf("want exactly one title argument, got %d", len(pos))
	}
	in.Title = pos[0]
	return in, nil
}

func runNew(cfg config.Config, args []string) int {
	in, err := parseNew(args)
	if err == nil && in.RepoPath == "" {
		err = fmt.Errorf("--repo is required")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord new:", err)
		fmt.Fprintln(os.Stderr, "usage: coord "+newUsage)
		return 2
	}
	svc, err := tasks.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord new:", err)
		return 1
	}
	defer svc.Close()
	t, err := svc.Create(context.Background(), in)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord new:", err)
		return 1
	}
	fmt.Println(t.ID)
	return 0
}
