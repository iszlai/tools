package hook

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/iszlai/tools/coord/internal/inbox"
	"github.com/iszlai/tools/coord/internal/store"
)

// KeyTurn is the dedupe key of the one inbox item that says how a worker's turn ended.
const KeyTurn = "turn"

// Update is the inbox kind for a turn that ended without the worker asking for anything.
const Update = "update"

// AskKinds maps `coord ask <kind>` to the inbox kind it opens when the turn ends.
var AskKinds = map[string]string{
	"answer": inbox.NeedsAnswer,
	"review": inbox.NeedsReview,
	"deploy": inbox.NeedsDeploy,
	"verify": inbox.NeedsVerify,
	"fyi":    Update,
}

// Ask records what the worker needs from the user; the Stop hook turns it into the turn's inbox item.
type Ask struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// RecordAsk stores an ask for the current turn of taskID.
func RecordAsk(ctx context.Context, st *store.Store, taskID, kind, text string) error {
	if _, ok := AskKinds[kind]; !ok {
		return fmt.Errorf("unknown kind %q (use answer, review, deploy, verify or fyi)", kind)
	}
	text = clipLine(text, 200)
	if text == "" {
		return errors.New("empty text")
	}
	if _, err := st.Get(ctx, taskID); err != nil {
		return err
	}
	b, _ := json.Marshal(Ask{Kind: kind, Text: text})
	return st.AddEvent(ctx, taskID, "ask", string(b))
}

// pendingAsk returns the latest ask recorded since the previous Stop, if any.
func pendingAsk(ctx context.Context, st *store.Store, taskID string) (Ask, bool) {
	var payload string
	err := st.DB().QueryRowContext(ctx, `SELECT payload FROM events WHERE task_id=? AND kind='ask'
		AND id > COALESCE((SELECT max(id) FROM events WHERE task_id=? AND kind='hook:Stop'), 0)
		ORDER BY id DESC LIMIT 1`, taskID, taskID).Scan(&payload)
	if err != nil {
		return Ask{}, false
	}
	var a Ask
	if json.Unmarshal([]byte(payload), &a) != nil || AskKinds[a.Kind] == "" {
		return Ask{}, false
	}
	return a, true
}

// endTurn opens the turn's inbox item: the worker's ask if it made one, else an "update" with the
// first sentence of its last message.
func endTurn(ctx context.Context, st *store.Store, ib *inbox.Inbox, taskID string, p Payload) error {
	if err := ib.ResolveKey(ctx, taskID, KeyTurn); err != nil {
		return err
	}
	if a, ok := pendingAsk(ctx, st, taskID); ok {
		_, err := ib.Add(ctx, taskID, AskKinds[a.Kind], a.Text, KeyTurn)
		return err
	}
	text := p.LastAssistantMessage
	if strings.TrimSpace(text) == "" {
		text = LastAssistantText(p.TranscriptPath, 4000)
	}
	detail := FirstSentence(text, 160)
	if detail == "" {
		detail = "Finished its turn"
	}
	_, err := ib.Add(ctx, taskID, Update, detail, KeyTurn)
	return err
}

var (
	mdLinkRe   = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	mdMarkRe   = regexp.MustCompile(`\*\*|__|~~`)
	mdLeadRe   = regexp.MustCompile(`^(?:#+\s*|[-*+]\s+|\d+[.)]\s+|>\s*)+`)
	sentenceRe = regexp.MustCompile(`[.!?](?:\s|$)`)
)

// FirstSentence returns the first sentence of a markdown message as plain text, cut to about max runes.
func FirstSentence(md string, max int) string {
	var line string
	for _, l := range strings.Split(md, "\n") {
		l = strings.TrimSpace(mdLeadRe.ReplaceAllString(strings.TrimSpace(l), ""))
		if l != "" && !strings.HasPrefix(l, "```") && !strings.HasPrefix(l, "|") && strings.Trim(l, "-=*_ ") != "" {
			line = l
			break
		}
	}
	line = mdMarkRe.ReplaceAllString(mdLinkRe.ReplaceAllString(line, "$1"), "")
	if loc := sentenceRe.FindStringIndex(line); loc != nil {
		line = line[:loc[0]+1]
	}
	return clipLine(line, max)
}

var (
	prURLRe  = regexp.MustCompile(`https://github\.com/([\w.-]+)/([\w.-]+)/pull/(\d+)`)
	prRefRe  = regexp.MustCompile(`(?i)\b(?:PR|pull request)\s*#(\d+)\b`)
	remoteRe = regexp.MustCompile(`github\.com[:/]([\w.-]+)/([\w.-]+?)(?:\.git)?/?$`)
)

// linkPRs records every GitHub PR mentioned in texts: full URLs, and "PR #N" for the task's own repo.
func linkPRs(ctx context.Context, st *store.Store, taskID string, texts ...string) error {
	repo := ""
	repoLooked := false
	ownRepo := func() string {
		if !repoLooked {
			repoLooked = true
			if row, err := st.Get(ctx, taskID); err == nil {
				for _, dir := range []string{row.Worktree, row.RepoPath} {
					out, err := exec.CommandContext(ctx, "git", "-C", dir, "remote", "get-url", "origin").Output()
					if err != nil {
						continue
					}
					if m := remoteRe.FindStringSubmatch(strings.TrimSpace(string(out))); m != nil {
						repo = m[1] + "/" + m[2]
						break
					}
				}
			}
		}
		return repo
	}
	var errs []error
	add := func(ownerRepo, num string) {
		n, err := strconv.Atoi(num)
		if err != nil || n <= 0 {
			return
		}
		errs = append(errs, st.AddTaskPR(ctx, taskID, fmt.Sprintf("https://github.com/%s/pull/%d", ownerRepo, n), n))
	}
	for _, t := range texts {
		for _, m := range prURLRe.FindAllStringSubmatch(t, -1) {
			add(m[1]+"/"+m[2], m[3])
		}
		for _, m := range prRefRe.FindAllStringSubmatch(t, -1) {
			if r := ownRepo(); r != "" {
				add(r, m[1])
			}
		}
	}
	return errors.Join(errs...)
}

// conversationTexts returns the user and assistant text of the last part of a transcript.
func conversationTexts(path string) []string {
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	const tail = 2 << 20
	if fi, err := f.Stat(); err == nil && fi.Size() > tail {
		if _, err := f.Seek(fi.Size()-tail, io.SeekStart); err != nil {
			return nil
		}
	}
	var out []string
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
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		if line.Type != "user" && line.Type != "assistant" {
			continue
		}
		if t := contentText(line.Message.Content); t != "" {
			out = append(out, t)
		}
	}
	return out
}
