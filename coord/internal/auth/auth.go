// Package auth checks the credentials workers need every morning: gcloud user credentials,
// gcloud ADC and MCP servers. coord never logs in to gcloud itself; it only checks
// tokens (discarding them) and tells the user which command to run. The MCP can't be
// checked cheaply, so a dated marker file records that the user confirmed a reauth today.
package auth

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iszlai/tools/coord/internal/config"
)

const (
	CheckGcloud = "gcloud"
	CheckADC    = "adc"
	CheckMCP    = "mcp"

	gcloudTimeout = 20 * time.Second
	reauthTimeout = 3 * time.Minute
)

// Check is the result of one credential check. Fix is the command the user runs themselves ("" for MCP).
type Check struct {
	ID      string `json:"id"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Fix     string `json:"fix"`
}

type Status struct {
	OK        bool      `json:"ok"`
	Checks    []Check   `json:"checks"`
	CheckedAt time.Time `json:"checkedAt"`
}

// Failing returns the checks that did not pass.
func (s Status) Failing() []Check {
	var out []Check
	for _, c := range s.Checks {
		if !c.OK {
			out = append(out, c)
		}
	}
	return out
}

// Run performs the configured checks: gcloud and ADC when gcloud is installed (in parallel), MCP when
// a reauth command is configured.
func Run(ctx context.Context, cfg config.Config) Status {
	var checks []Check
	if _, err := exec.LookPath(cfg.GcloudBin); err == nil {
		gc := make([]Check, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			gc[0] = gcloudCheck(ctx, cfg, CheckGcloud, "gcloud auth login",
				[]string{"auth", "print-access-token"}, "gcloud credentials expired")
		}()
		go func() {
			defer wg.Done()
			gc[1] = gcloudCheck(ctx, cfg, CheckADC, "gcloud auth application-default login",
				[]string{"auth", "application-default", "print-access-token"}, "gcloud application-default credentials expired")
		}()
		wg.Wait()
		checks = append(checks, gc...)
	}
	if len(cfg.MCPReauthCmd) > 0 {
		checks = append(checks, mcpCheck(cfg))
	}
	st := Status{OK: true, Checks: checks, CheckedAt: time.Now()}
	for _, c := range checks {
		st.OK = st.OK && c.OK
	}
	return st
}

// gcloudCheck passes when the token command exits 0. Its stdout (the token) and stderr go to
// /dev/null: the token is never printed, logged or stored.
func gcloudCheck(ctx context.Context, cfg config.Config, id, fix string, args []string, what string) Check {
	ctx, cancel := context.WithTimeout(ctx, gcloudTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.GcloudBin, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	if err := cmd.Run(); err != nil {
		return Check{ID: id, Fix: fix, Message: fmt.Sprintf("%s: run `%s` in a terminal", what, fix)}
	}
	return Check{ID: id, OK: true}
}

// MarkerPath is the file whose content is the local date (YYYY-MM-DD) the MCP reauth was confirmed.
func MarkerPath(cfg config.Config) string { return filepath.Join(cfg.DataDir, "auth", "mcp-ok") }

func today() string { return time.Now().Format("2006-01-02") }

func mcpCheck(cfg config.Config) Check {
	b, err := os.ReadFile(MarkerPath(cfg))
	if err == nil && strings.TrimSpace(string(b)) == today() {
		return Check{ID: CheckMCP, OK: true}
	}
	return Check{ID: CheckMCP, Message: "MCP auth not confirmed today: click \"Reauth MCP\" in coord's banner " +
		"(or run your reauth command), finish in the browser, then click \"Done\""}
}

// Confirm records that the user reauthed the MCP today.
func Confirm(cfg config.Config) error {
	p := MarkerPath(cfg)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(today()+"\n"), 0o644)
}

// Reauth runs the MCP reauth command (COORD_MCP_REAUTH, e.g. a script that opens an authorize
// URL in the browser) and returns its combined output. On failure the error carries the output.
func Reauth(ctx context.Context, cfg config.Config) (string, error) {
	if len(cfg.MCPReauthCmd) == 0 {
		return "", errors.New("no MCP reauth command configured")
	}
	ctx, cancel := context.WithTimeout(ctx, reauthTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.MCPReauthCmd[0], cfg.MCPReauthCmd[1:]...)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if text == "" {
			return "", fmt.Errorf("mcp reauth failed: %v", err)
		}
		return text, fmt.Errorf("mcp reauth failed: %v: %s", err, text)
	}
	return text, nil
}
