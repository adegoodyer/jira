// Package term formats text for a terminal: colour, tables, ages, and making text
// from Jira safe to print.
package term

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/mattn/go-runewidth"
)

// Style colours text, or leaves it alone when off.
type Style bool

func (s Style) wrap(code, text string) string {
	if !bool(s) || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (s Style) Bold(t string) string   { return s.wrap("1", t) }
func (s Style) Dim(t string) string    { return s.wrap("2", t) }
func (s Style) Red(t string) string    { return s.wrap("31", t) }
func (s Style) Green(t string) string  { return s.wrap("32", t) }
func (s Style) Yellow(t string) string { return s.wrap("33", t) }
func (s Style) Cyan(t string) string   { return s.wrap("36", t) }

// Clean removes control characters, so text from Jira can't move the cursor,
// change colours or worse. Line breaks and tabs stay.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		// Cf includes the marks that reverse the direction of text, but also the joiner inside emoji.
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && r != '‍' {
			return -1
		}
		return r
	}, s)
}

// Line is Clean for text that has to stay on one line.
func Line(s string) string { return strings.Join(strings.Fields(Clean(s)), " ") }

// Cell is one value in a table. Style is applied after the width is worked out.
type Cell struct {
	Text  string
	Style func(string) string
}

// Table lines up columns under a dim header, and shortens the last one to fit the width.
func Table(w io.Writer, style Style, width int, header []string, rows [][]Cell) {
	table(w, style, width, header, rows, "", true)
}

// Rows is a Table with no header, indented by pad.
func Rows(w io.Writer, style Style, width int, pad string, rows [][]Cell) {
	if len(rows) > 0 {
		table(w, style, width-len(pad), make([]string, len(rows[0])), rows, pad, false)
	}
}

func table(w io.Writer, style Style, width int, header []string, rows [][]Cell, pad string, showHeader bool) {
	widths := make([]int, len(header))
	for i, h := range header {
		widths[i] = runewidth.StringWidth(h)
	}
	for _, row := range rows {
		for i := range row {
			row[i].Text = Line(row[i].Text)
			widths[i] = max(widths[i], runewidth.StringWidth(row[i].Text))
		}
	}
	last := len(header) - 1
	used := 0
	for _, n := range widths[:last] {
		used += n + 2
	}
	room := max(width-used, 20)
	line := func(cells []Cell) {
		var b strings.Builder
		for i, c := range cells {
			text, pad := c.Text, ""
			if i == last {
				text = runewidth.Truncate(text, room, "…")
			} else {
				pad = strings.Repeat(" ", widths[i]-runewidth.StringWidth(text)+2)
			}
			if c.Style != nil {
				text = c.Style(text)
			}
			b.WriteString(text + pad)
		}
		_, _ = fmt.Fprintln(w, pad+strings.TrimRight(b.String(), " "))
	}
	if showHeader {
		head := make([]Cell, len(header))
		for i, h := range header {
			head[i] = Cell{h, style.Dim}
		}
		line(head)
	}
	for _, row := range rows {
		line(row)
	}
}

// Age is how long ago t was, or its date once that's more useful.
func Age(now, t time.Time) string {
	switch d := now.Sub(t); {
	case t.IsZero():
		return ""
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
	return t.Format(time.DateOnly)
}
