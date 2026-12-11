package cli

import (
	"os"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/hook"
)

func init() {
	Register(Command{
		Name:  "hook",
		Usage: "Claude Code hook handler (reads event JSON on stdin; needs COORD_TASK)",
		Run: func(cfg config.Config, args []string) int {
			hook.Run(cfg.DBPath, cfg.DataDir, os.Getenv("COORD_TASK"), os.Stdin)
			return 0 // never break claude
		},
	})
}
