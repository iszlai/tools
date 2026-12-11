package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/config"
	"github.com/iszlai/tools/coord/internal/store"
)

const (
	handoffStale     = 20 * time.Minute // handoff.md untouched this long counts as stale
	handoffBlockGap  = 30 * time.Minute // minimum time between two blocks
	transcriptWindow = 8 << 20          // only the tail of the transcript is inspected
)

func init() {
	Register(Command{
		Name:  "handoff-check",
		Usage: "Claude Code hook: nudge the worker to update handoff.md (Stop), log context pressure (--precompact)",
		Run: func(cfg config.Config, args []string) int {
			pre := len(args) > 0 && args[0] == "--precompact"
			return HandoffCheck(cfg, os.Stdin, os.Stdout, os.Getenv("COORD_TASK"), pre, time.Now())
		},
	})
}

type hookInput struct {
	TranscriptPath string `json:"transcript_path"`
	StopHookActive bool   `json:"stop_hook_active"`
}

// HandoffCheck implements `coord handoff-check`. It never fails the hook: problems mean "allow" (exit 0, no output).
func HandoffCheck(cfg config.Config, stdin io.Reader, stdout io.Writer, task string, precompact bool, now time.Time) int {
	if task == "" {
		return 0
	}
	if precompact {
		if st, err := store.Open(cfg.DBPath); err == nil {
			_ = st.AddEvent(context.Background(), task, "precompact", now.UTC().Format(time.RFC3339))
			_ = st.Close()
		}
		return 0
	}
	var in hookInput
	if err := json.NewDecoder(io.LimitReader(stdin, 1<<20)).Decode(&in); err != nil || in.StopHookActive {
		return 0
	}
	taskDir := filepath.Join(cfg.DataDir, "tasks", task)
	handoff := filepath.Join(taskDir, "handoff.md")
	fi, err := os.Stat(handoff)
	if err != nil || now.Sub(fi.ModTime()) <= handoffStale {
		return 0
	}
	stateFile := filepath.Join(taskDir, "handoff-check.json")
	if last := lastBlock(stateFile); !last.IsZero() && now.Sub(last) < handoffBlockGap {
		return 0
	}
	if in.TranscriptPath == "" || !editedSince(in.TranscriptPath, fi.ModTime()) {
		return 0
	}
	b, _ := json.Marshal(map[string]string{"last_block": now.UTC().Format(time.RFC3339)})
	_ = os.WriteFile(stateFile, b, 0o644)
	out, _ := json.Marshal(map[string]string{
		"decision": "block",
		"reason":   fmt.Sprintf("Before stopping, update %s (state, decisions, next step, open questions) so a fresh session could continue.", handoff),
	})
	fmt.Fprintln(stdout, string(out))
	return 0
}

func lastBlock(path string) time.Time {
	b, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}
	var s struct {
		LastBlock string `json:"last_block"`
	}
	if json.Unmarshal(b, &s) != nil {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339, s.LastBlock)
	return t
}

var editTools = map[string]bool{"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true, "Bash": true}

// editedSince reports whether the transcript has a file-editing or Bash tool call newer than since.
func editedSince(path string, since time.Time) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > transcriptWindow {
		_, _ = f.Seek(st.Size()-transcriptWindow, io.SeekStart)
		r := bufio.NewReader(f)
		_, _ = r.ReadBytes('\n') // drop the partial line
		return scanTranscript(r, since)
	}
	return scanTranscript(bufio.NewReader(f), since)
}

func scanTranscript(r *bufio.Reader, since time.Time) bool {
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && strings.Contains(string(line), `"tool_use"`) {
			var e struct {
				Timestamp string `json:"timestamp"`
				Message   struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &e) == nil {
				if ts, perr := time.Parse(time.RFC3339, e.Timestamp); perr == nil && ts.After(since) {
					var parts []struct{ Type, Name string }
					if json.Unmarshal(e.Message.Content, &parts) == nil {
						for _, p := range parts {
							if p.Type == "tool_use" && editTools[p.Name] {
								return true
							}
						}
					}
				}
			}
		}
		if err != nil {
			return false
		}
	}
}
