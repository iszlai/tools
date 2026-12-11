// Package vault finds Obsidian notes related to a new task with a cheap, deterministic keyword match.
package vault

import (
	"bufio"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxResults is how many notes Related returns at most.
const MaxResults = 5

const (
	titleWeight = 3        // per query word found in the filename or first heading
	bodyWeight  = 1        // per query word found in the body
	maxBody     = 32 << 10 // bytes of each note read for body matches
)

var skipDirs = map[string]bool{"attachments": true, "assets": true, "node_modules": true}

// Catalog files mention everything and would outrank real notes on body matches.
var skipFiles = map[string]bool{"index.md": true, "log.md": true}

var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`about above after again against all also and any are because been before being below
		between both but can could did does doing done down during each few for from further had has have having her here
		hers him his how into its itself just let more most much must not now off once only other our ours out over own
		same she should some such than that the their theirs them then there these they this those through too under until
		use used using very was were what when where which while who whom why will with would you your yours make new add
		get set need needs want task fix work please should`) {
		stopwords[w] = true
	}
}

// Words returns the distinct lowercased query words of text, without stopwords and words shorter than 3 letters.
func Words(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) < 3 || stopwords[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

type hit struct {
	rel, heading string
	score        int
}

// Related returns up to MaxResults notes under dir matching title+prompt, as markdown bullets
// "- <relative path> — <first heading>", best first. Empty when dir is unset/missing or nothing matches.
func Related(dir, title, prompt string) string {
	words := Words(title + " " + prompt)
	if dir == "" || len(words) == 0 {
		return ""
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ""
	}
	var hits []hit
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || skipDirs[strings.ToLower(name)]) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(name), ".md") || strings.HasPrefix(name, ".") || skipFiles[strings.ToLower(name)] {
			return nil
		}
		if h, ok := score(p, words); ok {
			h.rel, _ = filepath.Rel(dir, p)
			hits = append(hits, h)
		}
		return nil
	})
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].rel < hits[j].rel
	})
	if len(hits) > MaxResults {
		hits = hits[:MaxResults]
	}
	var b strings.Builder
	for _, h := range hits {
		b.WriteString("- " + filepath.ToSlash(h.rel) + " — " + h.heading + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func score(path string, words []string) (hit, bool) {
	f, err := os.Open(path)
	if err != nil {
		return hit{}, false
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, maxBody))
	if err != nil {
		return hit{}, false
	}
	heading := firstHeading(string(body))
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if heading == "" {
		heading = stem
	}
	titleText := strings.ToLower(stem + " " + heading)
	bodyText := strings.ToLower(string(body))
	s := 0
	for _, w := range words {
		if hasWord(titleText, w) {
			s += titleWeight
		}
		if hasWord(bodyText, w) {
			s += bodyWeight
		}
	}
	return hit{heading: heading, score: s}, s > 0
}

// hasWord reports whether w occurs in text as a whole word (text and w lowercased).
func hasWord(text, w string) bool {
	for i := 0; ; {
		j := strings.Index(text[i:], w)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(w)
		if !isWordByte(text, start-1) && !isWordByte(text, end) {
			return true
		}
		i = start + 1
	}
}

func isWordByte(text string, i int) bool {
	if i < 0 || i >= len(text) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(text[i:])
	if r == utf8.RuneError { // inside a multi-byte rune; treat as a letter
		return true
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// firstHeading is the text of the first "# " line, skipping YAML front matter.
func firstHeading(body string) string {
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 0, 64<<10), maxBody)
	inFront := false
	for i := 0; sc.Scan(); i++ {
		line := strings.TrimSpace(sc.Text())
		if i == 0 && line == "---" {
			inFront = true
			continue
		}
		if inFront {
			if line == "---" {
				inFront = false
			}
			continue
		}
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(line[2:])
		}
	}
	return ""
}
