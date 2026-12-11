package vault_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"github.com/iszlai/tools/coord/internal/vault"
)

type world struct {
	t      *testing.T
	dir    string
	result string
}

func (w *world) note(rel, heading, body string) error {
	p := filepath.Join(w.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte("---\ntags: [x]\n---\n# "+heading+"\n\n"+body+"\n"), 0o644)
}

func (w *world) vaultWith(tbl *godog.Table) error {
	w.dir = w.t.TempDir()
	for _, r := range tbl.Rows[1:] {
		if err := w.note(r.Cells[0].Value, r.Cells[1].Value, r.Cells[2].Value); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) moreNotes(n int, heading string) error {
	for i := range n {
		if err := w.note(fmt.Sprintf("wiki/extra/variant-%d.md", i), heading, "x"); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) lookup(title, prompt string) error {
	w.result = vault.Related(w.dir, title, prompt)
	return nil
}

func (w *world) lines() []string {
	if w.result == "" {
		return nil
	}
	return strings.Split(w.result, "\n")
}

func (w *world) resultN(n int, want string) error {
	l := w.lines()
	if len(l) < n || l[n-1] != want {
		return fmt.Errorf("result %d: want %q, got:\n%s", n, want, w.result)
	}
	return nil
}

func (w *world) notMention(sub string) error {
	if strings.Contains(strings.ToLower(w.result), strings.ToLower(sub)) {
		return fmt.Errorf("result mentions %q:\n%s", sub, w.result)
	}
	return nil
}

func (w *world) empty() error {
	if w.result != "" {
		return fmt.Errorf("want empty result, got:\n%s", w.result)
	}
	return nil
}

func (w *world) count(n int) error {
	if got := len(w.lines()); got != n {
		return fmt.Errorf("got %d results, want %d:\n%s", got, n, w.result)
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
			sc.Step(`^a temp vault with notes:$`, w.vaultWith)
			sc.Step(`^(\d+) more notes titled "([^"]*)"$`, w.moreNotes)
			sc.Step(`^I look up related notes for title "([^"]*)" and prompt "([^"]*)"$`, w.lookup)
			sc.Step(`^I look up related notes in a missing vault for title "([^"]*)"$`, func(title string) error {
				w.result = vault.Related(filepath.Join(w.dir, "nope"), title, "")
				return nil
			})
			sc.Step(`^I look up related notes with no vault configured for title "([^"]*)"$`, func(title string) error {
				w.result = vault.Related("", title, "")
				return nil
			})
			sc.Step(`^result (\d+) is "([^"]*)"$`, w.resultN)
			sc.Step(`^the result does not mention "([^"]*)"$`, w.notMention)
			sc.Step(`^the result is empty$`, w.empty)
			sc.Step(`^there are (\d+) results$`, w.count)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"features"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
