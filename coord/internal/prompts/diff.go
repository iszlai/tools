package prompts

import (
	"fmt"
	"strings"
)

// DiffDefault is a unified diff from an entry's default to its current content ("" if equal).
func DiffDefault(dataDir, name string) (string, error) {
	p, err := Get(dataDir, name)
	if err != nil {
		return "", err
	}
	return Diff("default/"+name, "current/"+name, p.Default, p.Content), nil
}

type diffOp struct {
	kind   byte // ' ', '-', '+'
	text   string
	ai, bi int // line index in a / b before this op
}

// Diff returns a unified diff (3 lines of context) of a -> b, or "" if they are equal.
// LCS-based; fine for prompt-sized inputs.
func Diff(nameA, nameB, a, b string) string {
	if a == b {
		return ""
	}
	al, bl := splitLines(a), splitLines(b)
	n, m := len(al), len(bl)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if al[i] == bl[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var ops []diffOp
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && al[i] == bl[j]:
			ops = append(ops, diffOp{' ', al[i], i, j})
			i, j = i+1, j+1
		case i < n && (j == m || lcs[i+1][j] >= lcs[i][j+1]):
			ops = append(ops, diffOp{'-', al[i], i, j})
			i++
		default:
			ops = append(ops, diffOp{'+', bl[j], i, j})
			j++
		}
	}

	const ctx = 3
	var changes []int
	for k, op := range ops {
		if op.kind != ' ' {
			changes = append(changes, k)
		}
	}
	if len(changes) == 0 { // only a trailing-newline difference
		return fmt.Sprintf("--- %s\n+++ %s\n(trailing newline differs)\n", nameA, nameB)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", nameA, nameB)
	for c := 0; c < len(changes); {
		start := max(0, changes[c]-ctx)
		last := changes[c]
		for c+1 < len(changes) && changes[c+1]-last <= 2*ctx {
			c++
			last = changes[c]
		}
		c++
		end := min(len(ops), last+ctx+1)
		aLen, bLen := 0, 0
		for _, op := range ops[start:end] {
			if op.kind != '+' {
				aLen++
			}
			if op.kind != '-' {
				bLen++
			}
		}
		aStart, bStart := ops[start].ai, ops[start].bi
		if aLen > 0 {
			aStart++
		}
		if bLen > 0 {
			bStart++
		}
		fmt.Fprintf(&sb, "@@ -%d,%d +%d,%d @@\n", aStart, aLen, bStart, bLen)
		for _, op := range ops[start:end] {
			sb.WriteByte(op.kind)
			sb.WriteString(op.text)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

func splitLines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
