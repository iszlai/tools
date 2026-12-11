package prompts

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// Agent is one subagent as `claude --agents` expects it.
type Agent struct {
	Description string   `json:"description"`
	Prompt      string   `json:"prompt"`
	Tools       []string `json:"tools,omitempty"`
	Model       string   `json:"model,omitempty"`
}

type parsedAgent struct {
	name string
	Agent
}

// parseAgent reads a Claude Code subagent file: YAML frontmatter (name, description,
// tools, model) between "---" lines, then the prompt body. Only flat "key: value" lines are
// supported; tools may be "A, B" or "[A, B]".
func parseAgent(src string) (parsedAgent, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	rest, ok := strings.CutPrefix(src, "---\n")
	if !ok {
		return parsedAgent{}, fmt.Errorf("agent: must start with a --- frontmatter block")
	}
	front, body, ok := strings.Cut(rest, "\n---")
	if !ok {
		return parsedAgent{}, fmt.Errorf("agent: frontmatter is not closed with ---")
	}
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[i+1:]
	} else {
		body = ""
	}
	var a parsedAgent
	for n, line := range strings.Split(front, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return parsedAgent{}, fmt.Errorf("agent: frontmatter line %d: expected key: value", n+1)
		}
		v = unquote(strings.TrimSpace(v))
		switch strings.TrimSpace(k) {
		case "name":
			a.name = v
		case "description":
			a.Description = v
		case "model":
			a.Model = v
		case "tools":
			for _, t := range strings.Split(strings.Trim(v, "[]"), ",") {
				if t = unquote(strings.TrimSpace(t)); t != "" {
					a.Tools = append(a.Tools, t)
				}
			}
		}
	}
	a.Prompt = strings.TrimSpace(body)
	switch {
	case a.name == "":
		return parsedAgent{}, fmt.Errorf("agent: frontmatter needs a name")
	case a.Description == "":
		return parsedAgent{}, fmt.Errorf("agent: frontmatter needs a description")
	case a.Prompt == "":
		return parsedAgent{}, fmt.Errorf("agent: the prompt body is empty")
	}
	return a, nil
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// AgentsJSON builds the JSON object `claude --agents` accepts, from the current agents/*.md
// (overrides applied): {"<name>": {"description", "prompt", "tools", "model"}}.
func AgentsJSON(dataDir string) (string, error) {
	out := map[string]Agent{}
	for _, m := range catalog {
		if path.Dir(m.name) != "agents" {
			continue
		}
		p, err := Get(dataDir, m.name)
		if err != nil {
			return "", err
		}
		a, err := parseAgent(p.Content)
		if err != nil {
			return "", fmt.Errorf("%s: %w", m.name, err)
		}
		out[a.name] = a.Agent
	}
	b, err := json.Marshal(out)
	return string(b), err
}
