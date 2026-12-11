package auth_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/iszlai/tools/coord/internal/auth"
	"github.com/iszlai/tools/coord/internal/cli"
	"github.com/iszlai/tools/coord/internal/config"
)

const secretToken = "ya29.SECRET-TOKEN-do-not-print"

type world struct {
	t         *testing.T
	root      string
	cfg       config.Config
	code      int
	out       string // what auth-check wrote to its writer
	leaked    string // anything written to the process's real stdout/stderr meanwhile
	reauthOut string
	reauthErr error
}

func (w *world) write(name, content string, mode os.FileMode) error {
	return os.WriteFile(filepath.Join(w.root, name), []byte(content), mode)
}

// fakeGcloud prints the token on stdout and stderr, then exits with the code in user-exit / adc-exit.
func (w *world) fakeGcloud() error {
	w.root = w.t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
echo %[1]s
echo %[1]s >&2
if [ "$2" = "application-default" ]; then exit $(cat %[2]s/adc-exit); fi
exit $(cat %[2]s/user-exit)
`, secretToken, w.root)
	if err := w.write("gcloud", script, 0o755); err != nil {
		return err
	}
	w.t.Setenv("COORD_GCLOUD", filepath.Join(w.root, "gcloud"))
	return nil
}

func (w *world) dataDir() error {
	w.t.Setenv("COORD_DATA", filepath.Join(w.root, "data"))
	w.t.Setenv("COORD_MCP_REAUTH", filepath.Join(w.root, "mcp-reauth"))
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	w.cfg = cfg
	return nil
}

func (w *world) gcloud(which, state string) error {
	code := "0"
	if state == "expired" {
		code = "1"
	}
	file := map[string]string{"user credentials are": "user-exit", "ADC is": "adc-exit"}[which]
	return w.write(file, code, 0o644)
}

func (w *world) marker(day string) error {
	d := time.Now()
	if day == "yesterday" {
		d = d.AddDate(0, 0, -1)
	}
	p := auth.MarkerPath(w.cfg)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(d.Format("2006-01-02")+"\n"), 0o644)
}

// runCheck runs the CLI command with the real stdout/stderr redirected so any leak is captured.
func (w *world) runCheck() error {
	leak, err := os.CreateTemp(w.root, "leak")
	if err != nil {
		return err
	}
	defer leak.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = leak, leak
	var buf bytes.Buffer
	w.code = cli.AuthCheck(w.cfg, &buf)
	os.Stdout, os.Stderr = oldOut, oldErr
	b, err := os.ReadFile(leak.Name())
	if err != nil {
		return err
	}
	w.out, w.leaked = buf.String(), string(b)
	return nil
}

func (w *world) exits(code int) error {
	if w.code != code {
		return fmt.Errorf("exit = %d, want %d; output:\n%s", w.code, code, w.out)
	}
	return nil
}

func (w *world) outputIs(s string) error {
	if strings.TrimSpace(w.out) != s {
		return fmt.Errorf("output = %q, want %q", w.out, s)
	}
	return nil
}

func (w *world) outputContains(s string) error {
	if !strings.Contains(w.out, s) {
		return fmt.Errorf("output lacks %q:\n%s", s, w.out)
	}
	return nil
}

func (w *world) outputLines(n int) error {
	if got := len(strings.Split(strings.TrimSpace(w.out), "\n")); got != n {
		return fmt.Errorf("output has %d lines, want %d:\n%s", got, n, w.out)
	}
	return nil
}

func (w *world) noToken() error {
	st := auth.Run(context.Background(), w.cfg)
	all := w.out + w.leaked + fmt.Sprintf("%+v", st)
	if strings.Contains(all, secretToken) || strings.Contains(all, "SECRET-TOKEN") {
		return fmt.Errorf("token leaked into output:\n%s", all)
	}
	return nil
}

func (w *world) confirm() error { return auth.Confirm(w.cfg) }

func (w *world) markerToday() error {
	b, err := os.ReadFile(auth.MarkerPath(w.cfg))
	if err != nil {
		return err
	}
	if want := time.Now().Format("2006-01-02"); strings.TrimSpace(string(b)) != want {
		return fmt.Errorf("marker = %q, want %q", b, want)
	}
	return nil
}

func (w *world) fakeReauth(outcome string) error {
	script := "#!/bin/sh\necho 'requesting a fresh authorize link...'\n" +
		"echo 'https://mcp.example.com/authorize?id=abc-123'\n"
	if outcome == "fails" {
		script = "#!/bin/sh\necho 'requesting a fresh authorize link...'\n" +
			"echo 'no authorize URL in the output:' >&2\necho 'Error: not logged in' >&2\nexit 1\n"
	}
	return w.write("mcp-reauth", script, 0o755)
}

func (w *world) reauth() error {
	w.reauthOut, w.reauthErr = auth.Reauth(context.Background(), w.cfg)
	return nil
}

func (w *world) reauthOK() error { return w.reauthErr }

func (w *world) reauthOutContains(s string) error {
	if !strings.Contains(w.reauthOut, s) {
		return fmt.Errorf("reauth output lacks %q:\n%s", s, w.reauthOut)
	}
	return nil
}

func (w *world) reauthFailed(s string) error {
	if w.reauthErr == nil || !strings.Contains(w.reauthErr.Error(), s) {
		return fmt.Errorf("reauth error = %v, want one mentioning %q", w.reauthErr, s)
	}
	return nil
}

func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &world{}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*w = world{t: t}
				return ctx, nil
			})
			sc.Step(`^a fake gcloud that prints a secret token$`, w.fakeGcloud)
			sc.Step(`^a temp coord data dir$`, w.dataDir)
			sc.Step(`^gcloud (user credentials are|ADC is) (valid|expired)$`, w.gcloud)
			sc.Step(`^the MCP marker is dated (today|yesterday)$`, w.marker)
			sc.Step(`^I run auth-check$`, w.runCheck)
			sc.Step(`^auth-check exits (\d+)$`, w.exits)
			sc.Step(`^the output is exactly "([^"]*)"$`, w.outputIs)
			sc.Step(`^the output contains "([^"]*)"$`, w.outputContains)
			sc.Step(`^the output has (\d+) lines?$`, w.outputLines)
			sc.Step(`^the secret token appears in no output$`, w.noToken)
			sc.Step(`^I confirm the MCP reauth$`, w.confirm)
			sc.Step(`^the MCP marker contains today's date$`, w.markerToday)
			sc.Step(`^a fake mcp-reauth that (succeeds|fails)$`, w.fakeReauth)
			sc.Step(`^I click Reauth MCP$`, w.reauth)
			sc.Step(`^reauth succeeded$`, w.reauthOK)
			sc.Step(`^the reauth output contains "([^"]*)"$`, w.reauthOutContains)
			sc.Step(`^reauth failed mentioning "([^"]*)"$`, w.reauthFailed)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"features"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
