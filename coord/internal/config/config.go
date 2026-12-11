// Package config resolves where coord keeps its data and which external commands it runs.
package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	DataDir      string   // board, captains-log, coord.db, tasks/, prompts/ ; $COORD_DATA or ~/repos/coord-ai
	WorktreeRoot string   // DataDir/worktrees (gitignored)
	DBPath       string   // DataDir/coord.db
	ThBin        string   // $COORD_TH or "th"
	TmuxBin      string   // $COORD_TMUX or "tmux"
	TmuxSocket   string   // $COORD_TMUX_SOCKET; "" = default server (so `tmux attach -t coord-TH-n` works from any terminal). Tests set a private one.
	ClaudeCmd    []string // $COORD_CLAUDE (shell words) or ["claude"]; tests point this at a fake
	GhBin        string   // $COORD_GH or "gh"; tests point this at a fake
	VaultDir     string   // $COORD_VAULT: markdown notes searched for context at task start; "" disables
	GcloudBin    string   // $COORD_GCLOUD or "gcloud"; only used to check tokens, never to log in
	MCPReauthCmd []string // $COORD_MCP_REAUTH (shell words): re-authorises MCP servers; "" disables the MCP check

	DeployCmd     string // $COORD_DEPLOY_CMD: typed after updating the default branch; {linear} = the task's Linear id
	ReviewChannel string // $COORD_REVIEW_CHANNEL or "#pr-reviews": where review requests are posted
	DeployChannel string // $COORD_DEPLOY_CHANNEL or "#deploys": where deploy PRs are posted
}

// Settings come from the environment, then from <DataDir>/coord.env (KEY=VALUE lines, # comments),
// so the desktop app, which doesn't see shell profile variables, can be configured too.

func Load() (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, err
	}
	data := os.Getenv("COORD_DATA")
	if data == "" {
		data = filepath.Join(home, "repos", "coord-ai")
	}
	file := readEnvFile(filepath.Join(data, "coord.env"))
	get := func(k, def string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		if v := file[k]; v != "" {
			return v
		}
		return def
	}
	c := Config{
		DataDir:       data,
		WorktreeRoot:  filepath.Join(data, "worktrees"),
		DBPath:        filepath.Join(data, "coord.db"),
		ThBin:         get("COORD_TH", "th"),
		TmuxBin:       get("COORD_TMUX", "tmux"),
		TmuxSocket:    get("COORD_TMUX_SOCKET", ""),
		ClaudeCmd:     []string{get("COORD_CLAUDE", "claude")},
		GhBin:         get("COORD_GH", "gh"),
		VaultDir:      get("COORD_VAULT", ""),
		GcloudBin:     get("COORD_GCLOUD", "gcloud"),
		MCPReauthCmd:  strings.Fields(get("COORD_MCP_REAUTH", "")),
		DeployCmd:     get("COORD_DEPLOY_CMD", ""),
		ReviewChannel: get("COORD_REVIEW_CHANNEL", "#pr-reviews"),
		DeployChannel: get("COORD_DEPLOY_CHANNEL", "#deploys"),
	}
	if strings.HasPrefix(c.VaultDir, "~/") {
		c.VaultDir = filepath.Join(home, c.VaultDir[2:])
	}
	return c, os.MkdirAll(c.WorktreeRoot, 0o755)
}

func readEnvFile(path string) map[string]string {
	m := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return m
}

// TmuxArgs prefixes args with -L <socket> when a private socket is configured.
func (c Config) TmuxArgs(args ...string) []string {
	if c.TmuxSocket == "" {
		return args
	}
	return append([]string{"-L", c.TmuxSocket}, args...)
}
