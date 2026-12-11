package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/iszlai/tools/coord/internal/auth"
	"github.com/iszlai/tools/coord/internal/config"
)

func init() {
	Register(Command{
		Name:  "auth-check",
		Usage: "auth-check: check gcloud, gcloud ADC and MCP auth (exit 1 + one line per failure)",
		Run: func(cfg config.Config, args []string) int {
			return AuthCheck(cfg, os.Stdout)
		},
	})
}

// AuthCheck prints "ok" and returns 0 when every check passes, else one line per failing check and 1.
func AuthCheck(cfg config.Config, stdout io.Writer) int {
	st := auth.Run(context.Background(), cfg)
	if st.OK {
		fmt.Fprintln(stdout, "ok")
		return 0
	}
	for _, c := range st.Failing() {
		fmt.Fprintln(stdout, c.Message)
	}
	return 1
}
