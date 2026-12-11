package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/store"
)

func init() {
	Register(Command{
		Name:  "set",
		Usage: "set <TH-n> linear=<ABC-123> [linear_url=https://...]: record task metadata",
		Run: func(cfg config.Config, args []string) int {
			return Set(cfg, args, os.Stdout, os.Stderr)
		},
	})
}

var linearIDRe = regexp.MustCompile(`^[A-Z][A-Z0-9]*-[0-9]+$`)

// setKeys maps the user-facing keys of `coord set` to tasks columns.
var setKeys = map[string]string{"linear": "linear_id", "linear_url": "linear_url"}

// Set implements `coord set <id> key=value ...`. Returns 2 on bad input, 1 on other failures.
func Set(cfg config.Config, args []string, stdout, stderr io.Writer) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, "usage: coord set <TH-n> linear=<ABC-123> [linear_url=https://...]")
		return 2
	}
	id := args[0]
	fields := map[string]any{}
	var parts []string
	for _, kv := range args[1:] {
		k, v, ok := strings.Cut(kv, "=")
		v = strings.TrimSpace(v)
		col, known := setKeys[k]
		if !ok || !known {
			fmt.Fprintf(stderr, "coord set: unknown key in %q (allowed: linear, linear_url)\n", kv)
			return 2
		}
		switch k {
		case "linear":
			v = strings.ToUpper(v)
			if !linearIDRe.MatchString(v) {
				fmt.Fprintf(stderr, "coord set: %q is not a Linear id like ABC-123\n", v)
				return 2
			}
		case "linear_url":
			if !strings.HasPrefix(v, "https://") || len(v) <= len("https://") {
				fmt.Fprintf(stderr, "coord set: linear_url must start with https:// (got %q)\n", v)
				return 2
			}
		}
		fields[col] = v
		parts = append(parts, k+"="+v)
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		fmt.Fprintln(stderr, "coord set:", err)
		return 1
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.Update(ctx, id, fields); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fmt.Fprintf(stderr, "coord set: no task %s\n", id)
			return 2
		}
		fmt.Fprintln(stderr, "coord set:", err)
		return 1
	}
	payload := strings.Join(parts, " ")
	if err := st.AddEvent(ctx, id, "linear-set", payload); err != nil {
		fmt.Fprintln(stderr, "coord set:", err)
		return 1
	}
	fmt.Fprintf(stdout, "coord: %s %s\n", id, payload)
	return 0
}
