// Package textdiff shows how one text differs from another, a line at a time.
package textdiff

import (
	"fmt"
	"strings"
)

// Lines describes the changes from a to b as a unified diff, with this many lines
// of context around each. It's "" when they're the same.
func Lines(a, b string, context int) string {
	x, y := split(a), split(b)
	// lcs[i][j] is the length of the longest common run of x[i:] and y[j:].
	lcs := make([][]int, len(x)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	type line struct {
		op   byte // ' ', '-' or '+'
		text string
		a, b int // line numbers, from 1
	}
	var lines []line
	i, j := 0, 0
	for i < len(x) || j < len(y) {
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			lines = append(lines, line{' ', x[i], i + 1, j + 1})
			i, j = i+1, j+1
		case i < len(x) && (j == len(y) || lcs[i+1][j] >= lcs[i][j+1]): // what goes, before what comes
			lines = append(lines, line{'-', x[i], i + 1, j + 1})
			i++
		default:
			lines = append(lines, line{'+', y[j], i + 1, j + 1})
			j++
		}
	}
	var out strings.Builder
	for k := 0; k < len(lines); {
		if lines[k].op == ' ' {
			k++
			continue
		}
		start := max(k-context, 0)
		end := k
		for end < len(lines) {
			if lines[end].op != ' ' {
				end++
				continue
			}
			run := end
			for run < len(lines) && lines[run].op == ' ' {
				run++
			}
			if run == len(lines) || run-end > 2*context {
				end = min(end+context, len(lines))
				break
			}
			end = run
		}
		fmt.Fprintf(&out, "@@ line %d @@\n", lines[start].a)
		for _, l := range lines[start:end] {
			fmt.Fprintf(&out, "%c %s\n", l.op, l.text)
		}
		k = end
	}
	return out.String()
}

func split(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
