package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/orchestrator"
	"github.com/iszlai/tools/coord/internal/tasks"
)

func init() {
	Register(Command{
		Name:  "brief",
		Usage: "brief: compact state for the orchestrator (open tasks, inbox, th next, recent log)",
		Run:   runBrief,
	})
}

func runBrief(cfg config.Config, args []string) int {
	svc, err := tasks.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord brief:", err)
		return 1
	}
	defer svc.Close()
	out, err := orchestrator.Brief(context.Background(), svc)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord brief:", err)
		return 1
	}
	fmt.Print(out)
	return 0
}
