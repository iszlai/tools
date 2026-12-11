package prompts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"github.com/iszlai/tools/coord/internal/prompts"
)

type world struct {
	t       *testing.T
	root    string // temp root; the data dir is a child so escapes would land here
	data    string
	list    []prompts.Entry
	agents  map[string]prompts.Agent
	saveErr error
}

func (w *world) fresh() error {
	w.root = w.t.TempDir()
	w.data = filepath.Join(w.root, "data dir")
	return os.MkdirAll(w.data, 0o755)
}

func (w *world) listPrompts() error { w.list = prompts.List(w.data); return nil }

func (w *world) listContains(name, group, kind string) error {
	for _, e := range w.list {
		if e.Name == name {
			if e.Group != group || e.Kind != kind {
				return fmt.Errorf("%s: group %q kind %q", name, e.Group, e.Kind)
			}
			if e.Description == "" || e.UsedBy == "" {
				return fmt.Errorf("%s: missing description or usedBy", name)
			}
			return nil
		}
	}
	return fmt.Errorf("%s not in list", name)
}

func (w *world) noneOverridden() error {
	for _, e := range w.list {
		if e.Overridden {
			return fmt.Errorf("%s is overridden", e.Name)
		}
	}
	return nil
}

func (w *world) save(name, content string) error {
	w.saveErr = prompts.Save(w.data, name, content)
	return nil
}

func (w *world) reset(name string) error { return prompts.Reset(w.data, name) }

func (w *world) overridden(name string, want bool) error {
	for _, e := range prompts.List(w.data) {
		if e.Name == name {
			if e.Overridden != want {
				return fmt.Errorf("%s overridden=%v, want %v", name, e.Overridden, want)
			}
			p, err := prompts.Get(w.data, name)
			if err != nil {
				return err
			}
			if p.Overridden != want {
				return fmt.Errorf("Get(%s).Overridden=%v", name, p.Overridden)
			}
			return nil
		}
	}
	return fmt.Errorf("%s not listed", name)
}

func (w *world) boot(id string) (string, error) {
	return prompts.Boot(w.data, prompts.BootData{ID: id, Title: "t", Prompt: "p", Worktree: "/wt/" + id})
}

func (w *world) bootIs(id, want string) error {
	got, err := w.boot(id)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("boot = %q, want %q", got, want)
	}
	return nil
}

func (w *world) bootContains(id, want string) error {
	got, err := w.boot(id)
	if err != nil {
		return err
	}
	if !strings.Contains(got, want) {
		return fmt.Errorf("boot does not contain %q:\n%s", want, got)
	}
	return nil
}

func (w *world) allTemplatesRender() error {
	data := map[string]any{
		"boot.md.tmpl":                 prompts.BootData{ID: "TH-1", Title: "T", Prompt: "P", HandoffPath: "/h.md"},
		"respawn-preamble.md.tmpl":     prompts.RespawnData{ID: "TH-1", Title: "T"},
		"slack/review-request.md.tmpl": prompts.SlackData{ID: "TH-1", Title: "T", PRURL: "https://x/pr/5", PRNumber: 5, Repo: "r", Summary: "S", LinearID: "ABC-1", LinearURL: "https://l/ABC-1"},
		"slack/deploy.md.tmpl":         prompts.SlackData{ID: "TH-1", Title: "T", PRURL: "https://x/pr/5", PRNumber: 5, Repo: "r"},
		"orchestrator.md.tmpl":         prompts.OrchestratorData{DataDir: "/d", HandoffPath: "/d/orchestrator/handoff.md"},
		"done.md.tmpl":                 prompts.DoneData{ID: "TH-1", Title: "T", HandoffPath: "/h.md", VaultDir: "/v"},
		"verify.md.tmpl":               prompts.VerifyData{ID: "TH-1", Title: "T", Env: "staging"},
	}
	for _, e := range prompts.List(w.data) {
		if e.Kind != prompts.KindTemplate {
			continue
		}
		d, ok := data[e.Name]
		if !ok {
			return fmt.Errorf("no test data for %s", e.Name)
		}
		out, err := prompts.Render(w.data, e.Name, d)
		if err != nil {
			return err
		}
		if !strings.Contains(out, "T") || strings.Contains(out, "<no value>") {
			return fmt.Errorf("%s rendered badly:\n%s", e.Name, out)
		}
	}
	return nil
}

func (w *world) saveFails(sub string) error {
	if w.saveErr == nil {
		return fmt.Errorf("save succeeded, want error mentioning %q", sub)
	}
	if !strings.Contains(w.saveErr.Error(), sub) {
		return fmt.Errorf("error %q does not mention %q", w.saveErr, sub)
	}
	return nil
}

func (w *world) noOverrideFile(name string) error {
	dir := filepath.Join(w.data, "prompts")
	return filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("unexpected file %s", p)
		}
		return nil
	})
}

func (w *world) nothingOutside() error {
	return filepath.Walk(w.root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("unexpected file %s", p)
		}
		return nil
	})
}

func (w *world) buildAgents() error {
	s, err := prompts.AgentsJSON(w.data)
	if err != nil {
		return err
	}
	w.agents = nil
	return json.Unmarshal([]byte(s), &w.agents)
}

func (w *world) agentsAre(names string) error {
	want := strings.Split(names, ", ")
	if len(w.agents) != len(want) {
		return fmt.Errorf("got %d agents, want %d", len(w.agents), len(want))
	}
	for _, n := range want {
		if _, ok := w.agents[n]; !ok {
			return fmt.Errorf("agent %q missing", n)
		}
	}
	return nil
}

func (w *world) agentsComplete() error {
	for n, a := range w.agents {
		if a.Description == "" || a.Prompt == "" || a.Model == "" {
			return fmt.Errorf("agent %s incomplete: %+v", n, a)
		}
		if strings.HasPrefix(a.Prompt, "---") {
			return fmt.Errorf("agent %s prompt still has frontmatter", n)
		}
	}
	return nil
}

func (w *world) agentModelTool(name, model, tool string) error {
	a := w.agents[name]
	if a.Model != model {
		return fmt.Errorf("model %q", a.Model)
	}
	for _, t := range a.Tools {
		if t == tool {
			return nil
		}
	}
	return fmt.Errorf("tools %v lack %q", a.Tools, tool)
}

func (w *world) saveAgent(name, desc, prompt string) error {
	return prompts.Save(w.data, name, fmt.Sprintf("---\nname: investigator\ndescription: %s\nmodel: sonnet\n---\n%s\n", desc, prompt))
}

func (w *world) agentIs(name, desc, prompt string) error {
	a := w.agents[name]
	if a.Description != desc || a.Prompt != prompt {
		return fmt.Errorf("agent %s = %+v", name, a)
	}
	return nil
}

func (w *world) replaceFirstLine(name, line string) error {
	p, err := prompts.Get(w.data, name)
	if err != nil {
		return err
	}
	_, rest, _ := strings.Cut(p.Default, "\n")
	return prompts.Save(w.data, name, line+"\n"+rest)
}

func (w *world) diff(name string) (string, error) { return prompts.DiffDefault(w.data, name) }

func (w *world) diffHasLine(name, prefix string, exact bool, sign string) error {
	d, err := w.diff(name)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(d, "--- ") || !strings.Contains(d, "\n@@ -1,") {
		return fmt.Errorf("not a unified diff:\n%s", d)
	}
	for _, l := range strings.Split(d, "\n") {
		if strings.HasPrefix(l, sign+sign) { // header
			continue
		}
		if (exact && l == sign+prefix) || (!exact && strings.HasPrefix(l, sign+prefix)) {
			return nil
		}
	}
	return fmt.Errorf("diff lacks %s%q:\n%s", sign, prefix, d)
}

func (w *world) diffEmpty(name string) error {
	d, err := w.diff(name)
	if err != nil {
		return err
	}
	if d != "" {
		return fmt.Errorf("diff not empty:\n%s", d)
	}
	return nil
}

func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &world{t: t}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*w = world{t: t}
				return ctx, nil
			})
			sc.Step(`^a fresh coord data dir$`, w.fresh)
			sc.Step(`^I list the prompts$`, w.listPrompts)
			sc.Step(`^the list contains "([^"]*)" in group "([^"]*)" of kind "([^"]*)"$`, w.listContains)
			sc.Step(`^no prompt is overridden$`, w.noneOverridden)
			sc.Step(`^I save "([^"]*)" as "([^"]*)"$`, w.save)
			sc.Step(`^I reset "([^"]*)"$`, w.reset)
			sc.Step(`^"([^"]*)" is overridden$`, func(n string) error { return w.overridden(n, true) })
			sc.Step(`^"([^"]*)" is not overridden$`, func(n string) error { return w.overridden(n, false) })
			sc.Step(`^Boot for task "([^"]*)" renders "([^"]*)"$`, w.bootIs)
			sc.Step(`^Boot for task "([^"]*)" renders text containing "([^"]*)"$`, w.bootContains)
			sc.Step(`^every default template renders without error$`, w.allTemplatesRender)
			sc.Step(`^the save fails with an error mentioning "([^"]*)"$`, w.saveFails)
			sc.Step(`^no override file exists for "([^"]*)"$`, w.noOverrideFile)
			sc.Step(`^nothing was written outside the prompts dir$`, w.nothingOutside)
			sc.Step(`^I build the agents JSON$`, w.buildAgents)
			sc.Step(`^it is a JSON object with agents "([^"]*)"$`, w.agentsAre)
			sc.Step(`^every agent has a description and a prompt$`, w.agentsComplete)
			sc.Step(`^agent "([^"]*)" has model "([^"]*)" and tool "([^"]*)"$`, w.agentModelTool)
			sc.Step(`^I save "([^"]*)" with description "([^"]*)" and prompt "([^"]*)"$`, w.saveAgent)
			sc.Step(`^agent "([^"]*)" has description "([^"]*)" and prompt "([^"]*)"$`, w.agentIs)
			sc.Step(`^I save "([^"]*)" with its first line replaced by "([^"]*)"$`, w.replaceFirstLine)
			sc.Step(`^the diff for "([^"]*)" has a removed line starting with "([^"]*)"$`, func(n, p string) error {
				return w.diffHasLine(n, p, false, "-")
			})
			sc.Step(`^the diff for "([^"]*)" has an added line "([^"]*)"$`, func(n, p string) error {
				return w.diffHasLine(n, p, true, "+")
			})
			sc.Step(`^the diff for "([^"]*)" is empty$`, w.diffEmpty)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"../../features/prompts.feature"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("godog scenarios failed")
	}
}
