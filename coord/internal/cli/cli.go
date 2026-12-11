// Package cli is the command-line face of the coord binary: `coord <command>` runs a subcommand
// instead of the desktop app (used by Claude Code hooks, workers and the orchestrator).
// Each feature registers its commands from its own file via Register in an init func.
package cli

import (
	"fmt"
	"os"
	"sort"

	"github.com/iszlai/tools/coord/internal/config"
)

// Command runs with the loaded config and the args after the command name; it returns an exit code.
type Command struct {
	Name, Usage string
	Run         func(cfg config.Config, args []string) int
}

var commands = map[string]Command{}

// Register adds a subcommand. Call from init().
func Register(c Command) { commands[c.Name] = c }

// Is reports whether argv asks for a CLI command rather than the GUI.
func Is(argv []string) bool {
	if len(argv) < 2 {
		return false
	}
	_, ok := commands[argv[1]]
	return ok || argv[1] == "help" || argv[1] == "-h" || argv[1] == "--help"
}

// Main runs the command in argv[1] and returns the exit code.
func Main(argv []string) int {
	c, ok := commands[argv[1]]
	if !ok {
		usage()
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "coord:", err)
		return 1
	}
	return c.Run(cfg, argv[2:])
}

func usage() {
	fmt.Println("coord — run with no arguments for the desktop app, or:")
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Printf("  %-10s %s\n", n, commands[n].Usage)
	}
}
