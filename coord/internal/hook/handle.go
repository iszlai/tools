package hook

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/store"
)

// Payload is the subset of the Claude Code hook input coord uses.
type Payload struct {
	Event          string `json:"hook_event_name"`
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Message        string `json:"message"`
	// NotificationType is "permission_prompt", "idle_prompt", ... on Notification events.
	NotificationType string `json:"notification_type"`
	Prompt           string `json:"prompt"` // UserPromptSubmit
	StopHookActive   bool   `json:"stop_hook_active"`
	// LastAssistantMessage is sent by Claude Code with Stop (verified 2026-12-11); the transcript is the fallback.
	LastAssistantMessage string `json:"last_assistant_message"`
}

// Handle applies one hook event to the task's state and inbox.
func Handle(ctx context.Context, st *store.Store, taskID string, p Payload) error {
	ib := inbox.New(st.DB())
	now := time.Now().UTC().Format(time.RFC3339)
	set := func(state string) error {
		return st.Update(ctx, taskID, map[string]any{"state": state, "state_at": now})
	}
	var err error
	switch p.Event {
	case "UserPromptSubmit", "PreToolUse":
		if err = set("working"); err == nil {
			err = errors.Join(ib.ResolveKey(ctx, taskID, inbox.NeedsAnswer), ib.ResolveKey(ctx, taskID, KeyTurn))
		}
		if p.Event == "UserPromptSubmit" {
			err = errors.Join(err, linkPRs(ctx, st, taskID, p.Prompt))
		}
	case "Notification":
		if isIdle(p) {
			// The idle reminder follows a Stop whose turn item is already in the inbox; adding it would duplicate that.
			break
		}
		if err = set("waiting"); err == nil {
			detail := clipLine(p.Message, 160)
			if detail == "" {
				detail = "Needs your attention"
			}
			_, err = ib.Add(ctx, taskID, inbox.NeedsAnswer, detail, "")
		}
	case "Stop":
		if err = set("idle"); err == nil {
			err = endTurn(ctx, st, ib, taskID, p)
		}
		err = errors.Join(err, linkPRs(ctx, st, taskID, append(conversationTexts(p.TranscriptPath), p.LastAssistantMessage)...))
	default:
		return nil
	}
	if err != nil {
		return err
	}
	return st.AddEvent(ctx, taskID, "hook:"+p.Event, p.Message)
}

// isIdle reports Claude Code's "waiting for your input" reminder, sent a while after a turn ends.
func isIdle(p Payload) bool {
	return p.NotificationType == "idle_prompt" || strings.Contains(strings.ToLower(p.Message), "waiting for your input")
}

// Run is the `coord hook` entry point: it never fails. Errors go to <dataDir>/hook.log.
func Run(dbPath, dataDir, taskID string, stdin io.Reader) {
	if taskID == "" {
		return
	}
	logf := func(format string, a ...any) {
		f, err := os.OpenFile(dataDir+"/hook.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		defer f.Close()
		fmt.Fprintf(f, "%s %s: %s\n", time.Now().Format(time.RFC3339), taskID, fmt.Sprintf(format, a...))
	}
	defer func() {
		if r := recover(); r != nil {
			logf("panic: %v", r)
		}
	}()
	var p Payload
	if err := json.NewDecoder(io.LimitReader(stdin, 4<<20)).Decode(&p); err != nil {
		logf("decode: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := store.Open(dbPath)
	if err != nil {
		logf("open store: %v", err)
		return
	}
	defer st.Close()
	if err := Handle(ctx, st, taskID, p); err != nil {
		logf("%s: %v", p.Event, err)
	}
}

// LastAssistantText returns the text of the last assistant message in a transcript JSONL file,
// collapsed to one line and cut to about max runes. Empty when unavailable.
func LastAssistantText(path string, max int) string {
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	const tail = 512 << 10
	if fi, err := f.Stat(); err == nil && fi.Size() > tail {
		if _, err := f.Seek(fi.Size()-tail, io.SeekStart); err != nil {
			return ""
		}
	}
	var last string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		var line struct {
			Type    string `json:"type"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil { // includes a partial first line after the seek
			continue
		}
		if line.Type != "assistant" && line.Message.Role != "assistant" {
			continue
		}
		if t := contentText(line.Message.Content); t != "" {
			last = t
		}
	}
	last = strings.Join(strings.Fields(last), " ")
	if r := []rune(last); len(r) > max {
		last = strings.TrimSpace(string(r[:max])) + "…"
	}
	return last
}

func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, " ")
}

// clipLine collapses whitespace to single spaces and cuts to about max runes.
func clipLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}
