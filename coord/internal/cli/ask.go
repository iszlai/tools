package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/hook"
	"github.com/iszlai/tools/coord/internal/store"
)

func init() {
	Register(Command{
		Name:  "ask",
		Usage: `ask <answer|review|deploy|verify|fyi> "<one sentence>": what this task needs from the user when the turn ends`,
		Run: func(cfg config.Config, args []string) int {
			task := os.Getenv("COORD_TASK")
			if task == "" || len(args) < 2 {
				fmt.Fprintln(os.Stderr, `usage (inside a coord task): coord ask <answer|review|deploy|verify|fyi> "<one sentence>"`)
				return 2
			}
			st, err := store.Open(cfg.DBPath)
			if err != nil {
				fmt.Fprintln(os.Stderr, "coord ask:", err)
				return 1
			}
			defer st.Close()
			if err := hook.RecordAsk(context.Background(), st, task, args[0], strings.Join(args[1:], " ")); err != nil {
				fmt.Fprintln(os.Stderr, "coord ask:", err)
				return 2
			}
			fmt.Println("ok: shown in coord's Waiting on me when this turn ends")
			return 0
		},
	})
}
