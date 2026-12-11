package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadReadsCoordEnvFile(t *testing.T) {
	data := t.TempDir()
	t.Setenv("COORD_DATA", data)
	t.Setenv("COORD_GH", "/env/gh")
	for _, k := range []string{"COORD_VAULT", "COORD_DEPLOY_CMD", "COORD_REVIEW_CHANNEL", "COORD_DEPLOY_CHANNEL", "COORD_MCP_REAUTH"} {
		t.Setenv(k, "")
	}
	env := "# comment\nCOORD_DEPLOY_CMD=deploy -t {linear}\nCOORD_REVIEW_CHANNEL=\"#reviews\"\nCOORD_GH=/file/gh\nCOORD_VAULT=~/notes\n"
	if err := os.WriteFile(filepath.Join(data, "coord.env"), []byte(env), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	for name, got := range map[string][2]string{
		"deploy cmd":     {c.DeployCmd, "deploy -t {linear}"},
		"review channel": {c.ReviewChannel, "#reviews"},
		"deploy channel": {c.DeployChannel, "#deploys"},
		"env wins":       {c.GhBin, "/env/gh"},
		"vault ~":        {c.VaultDir, filepath.Join(home, "notes")},
	} {
		if got[0] != got[1] {
			t.Errorf("%s: got %q, want %q", name, got[0], got[1])
		}
	}
	if len(c.MCPReauthCmd) != 0 {
		t.Errorf("MCP reauth should be off by default, got %v", c.MCPReauthCmd)
	}
}
