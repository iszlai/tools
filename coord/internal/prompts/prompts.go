// Package prompts is the catalog of prompts coord hands to Claude sessions: embedded
// defaults in defaults/, each overridable by a file at <dataDir>/prompts/<same path>.
package prompts

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed defaults
var defaultsFS embed.FS

// Kinds of catalog entries.
const (
	KindTemplate = "template" // Go text/template, validated on save
	KindText     = "text"
)

// Groups shown in the Prompts view, in display order.
const (
	GroupSession   = "Session prompts"
	GroupAgents    = "Subagents"
	GroupTemplates = "Templates"
)

// Entry describes one catalog item.
type Entry struct {
	Name        string `json:"name"` // path relative to the prompts dir, e.g. "agents/investigator.md"
	Group       string `json:"group"`
	Description string `json:"description"`
	UsedBy      string `json:"usedBy"`
	Kind        string `json:"kind"`
	Overridden  bool   `json:"overridden"`
}

// Prompt is one entry's current and default content.
type Prompt struct {
	Name       string `json:"name"`
	Content    string `json:"content"` // override if present, else default
	Default    string `json:"default"`
	Overridden bool   `json:"overridden"`
}

// BootData is the data the bootstrap prompt template is rendered with.
type BootData struct {
	ID, Title, Prompt, Repo, Branch, Worktree, DataDir, HandoffPath string
	VaultContext                                                    string // S11: related vault notes, filled at task start
}

// RespawnData is the data for respawn-preamble.md.tmpl.
type RespawnData struct {
	ID, Title string
}

// SlackData is the data for the slack/*.md.tmpl drafts.
type SlackData struct {
	ID, Title, PRURL string
	PRNumber         int
	Repo, Summary    string
	LinearID         string
	LinearURL        string
}

// VerifyData is the data for verify.md.tmpl.
type VerifyData struct {
	ID, Title, Env string
}

// DoneData is the data for done.md.tmpl.
type DoneData struct {
	ID, Title, HandoffPath, VaultDir string
}

// OrchestratorData is the data for orchestrator.md.tmpl (S9).
type OrchestratorData struct {
	DataDir, HandoffPath string
}

type meta struct {
	name, group, description, usedBy string
	sample                           any // zero value of the template's data; used to validate on save
}

var catalog = []meta{
	{"boot.md.tmpl", GroupSession, "Bootstrap prompt and worker contract for a new task.", "New task: first message to claude", BootData{}},
	{"respawn-preamble.md.tmpl", GroupSession, "Opening lines of a respawned session, before the handoff.", "Respawn", RespawnData{}},
	{"orchestrator.md.tmpl", GroupSession, "Role and rules of the orchestrator, the main thread you talk to.", "Orchestrator: start and respawn", OrchestratorData{}},
	{"agents/side-quest.md", GroupAgents, "Diagrams, docs formatting and other tangents; returns only the artifact path.", "Worker sessions (claude --agents)", nil},
	{"agents/investigator.md", GroupAgents, "Read-only code, log and BigQuery exploration; returns a short conclusion with evidence.", "Worker sessions (claude --agents)", nil},
	{"agents/pr-reviewer-responder.md", GroupAgents, "Reads PR review threads via gh and proposes or applies fixes.", "Worker sessions (claude --agents)", nil},
	{"slack/review-request.md.tmpl", GroupTemplates, "Slack draft asking for a PR review (channel: COORD_REVIEW_CHANNEL).", "needs-post: PR review request", SlackData{}},
	{"slack/deploy.md.tmpl", GroupTemplates, "Slack draft for deploy PRs (channel: COORD_DEPLOY_CHANNEL).", "needs-post: deploy PRs", SlackData{}},
	{"verify.md.tmpl", GroupTemplates, "Sent to a worker after deploy: check logs, data and metrics and report.", "Verify button (after deploy)", VerifyData{}},
	{"done.md.tmpl", GroupSession, "Sent to the worker when you press Done: capture the task to the vault, finalise handoff.md, stop.", "Done button (capture to vault)", DoneData{}},
}

func lookup(name string) (meta, error) {
	if name == "" || filepath.IsAbs(name) || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) {
		return meta{}, fmt.Errorf("invalid prompt name %q", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." || part == "." || part == "" {
			return meta{}, fmt.Errorf("invalid prompt name %q", name)
		}
	}
	for _, m := range catalog {
		if m.name == name {
			return m, nil
		}
	}
	return meta{}, fmt.Errorf("unknown prompt %q", name)
}

func kindOf(name string) string {
	if strings.HasSuffix(name, ".tmpl") {
		return KindTemplate
	}
	return KindText
}

func overridePath(dataDir, name string) string {
	return filepath.Join(dataDir, "prompts", filepath.FromSlash(name))
}

func defaultContent(name string) (string, error) {
	b, err := defaultsFS.ReadFile(path.Join("defaults", name))
	return string(b), err
}

func isOverridden(dataDir, name string) bool {
	st, err := os.Stat(overridePath(dataDir, name))
	return err == nil && st.Mode().IsRegular()
}

// List returns the catalog in display order.
func List(dataDir string) []Entry {
	out := make([]Entry, 0, len(catalog))
	for _, m := range catalog {
		out = append(out, Entry{
			Name: m.name, Group: m.group, Description: m.description, UsedBy: m.usedBy,
			Kind: kindOf(m.name), Overridden: isOverridden(dataDir, m.name),
		})
	}
	return out
}

// Get returns an entry's current content (override if present), its default and whether it is overridden.
func Get(dataDir, name string) (Prompt, error) {
	if _, err := lookup(name); err != nil {
		return Prompt{}, err
	}
	def, err := defaultContent(name)
	if err != nil {
		return Prompt{}, err
	}
	p := Prompt{Name: name, Content: def, Default: def}
	b, err := os.ReadFile(overridePath(dataDir, name))
	switch {
	case err == nil:
		p.Content, p.Overridden = string(b), true
	case !errors.Is(err, fs.ErrNotExist):
		return Prompt{}, err
	}
	return p, nil
}

// Save validates content and writes it as the override. Saving content equal to the
// default removes the override instead.
func Save(dataDir, name, content string) error {
	m, err := lookup(name)
	if err != nil {
		return err
	}
	if err := validate(m, content); err != nil {
		return err
	}
	if def, err := defaultContent(name); err == nil && def == content {
		return Reset(dataDir, name)
	}
	dst := overridePath(dataDir, name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func validate(m meta, content string) error {
	if kindOf(m.name) == KindTemplate {
		t, err := template.New(m.name).Parse(content)
		if err != nil {
			return fmt.Errorf("template: %w", err)
		}
		if m.sample != nil {
			if err := t.Execute(io.Discard, m.sample); err != nil {
				return fmt.Errorf("template: %w", err)
			}
		}
	}
	if strings.HasPrefix(m.name, "agents/") {
		if _, err := parseAgent(content); err != nil {
			return err
		}
	}
	return nil
}

// Reset deletes the override so the default applies again.
func Reset(dataDir, name string) error {
	if _, err := lookup(name); err != nil {
		return err
	}
	err := os.Remove(overridePath(dataDir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Render executes a template entry's current content with data.
func Render(dataDir, name string, data any) (string, error) {
	p, err := Get(dataDir, name)
	if err != nil {
		return "", err
	}
	if kindOf(name) != KindTemplate {
		return p.Content, nil
	}
	t, err := template.New(name).Parse(p.Content)
	if err != nil {
		return "", fmt.Errorf("prompt %s: %w", name, err)
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "", fmt.Errorf("prompt %s: %w", name, err)
	}
	return b.String(), nil
}

// Boot renders the bootstrap prompt for a new task, honouring a user override in dataDir.
func Boot(dataDir string, d BootData) (string, error) {
	return Render(dataDir, "boot.md.tmpl", d)
}
