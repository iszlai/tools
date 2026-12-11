package main

import (
	"context"
	"embed"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/iszlai/tools/coord/internal/cli"
	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/tasks"
	"github.com/iszlai/tools/coord/internal/term"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	extendPath()
	ensureUTF8Locale()
	if cli.Is(os.Args) {
		os.Exit(cli.Main(os.Args))
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	svc, err := tasks.New(cfg)
	if err != nil {
		log.Fatalf("tasks: %v", err)
	}
	app := NewApp(svc)

	// App + Edit menus give the webview the standard Cmd+C / Cmd+V / Cmd+A / Cmd+Q shortcuts.
	appMenu := menu.NewMenu()
	appMenu.Append(menu.AppMenu())
	appMenu.Append(menu.EditMenu())

	err = wails.Run(&options.App{
		Title:            "OrbitDeck",
		Width:            1400,
		Height:           900,
		MinWidth:         800,
		MinHeight:        500,
		Menu:             appMenu,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 14, G: 15, B: 17, A: 1},
		OnStartup: func(ctx context.Context) {
			app.startup(ctx)
			app.terms = term.NewManager(cfg, func(event string, data ...interface{}) {
				runtime.EventsEmit(ctx, event, data...)
			})
			app.startFeatures(ctx)
		},
		OnShutdown: app.shutdown,
		Bind:       []interface{}{app},
	})
	if err != nil {
		log.Fatalf("wails: %v", err)
	}
}

// extendPath adds the usual Homebrew / user bin dirs: apps launched from Finder get a
// minimal PATH, which would hide tmux, th and claude.
func extendPath() {
	home, _ := os.UserHomeDir()
	have := map[string]bool{}
	parts := filepath.SplitList(os.Getenv("PATH"))
	for _, p := range parts {
		have[p] = true
	}
	for _, p := range []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local/bin"), filepath.Join(home, "go/bin")} {
		if !have[p] {
			parts = append(parts, p)
		}
	}
	os.Setenv("PATH", strings.Join(parts, string(os.PathListSeparator)))
}

// ensureUTF8Locale sets LANG when no locale is set (apps started from Finder or the Dock get none).
// Without it the tmux server and claude run in the C locale and tmux draws symbols as "_".
func ensureUTF8Locale() {
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if os.Getenv(k) != "" {
			return
		}
	}
	_ = os.Setenv("LANG", "en_US.UTF-8")
}
