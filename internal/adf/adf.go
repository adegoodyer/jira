// Package adf converts between Markdown and the Atlassian Document Format, which Jira
// keeps descriptions and comments in.
package adf

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type node struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Marks   []mark         `json:"marks,omitempty"`
	Content []node         `json:"content,omitempty"`
}

type mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

// Markdown converts a document. Nodes it doesn't know keep their text, and ones
// without any show their type in brackets, so nothing disappears silently.
func Markdown(doc []byte) (string, error) {
	var root node
	if err := json.Unmarshal(doc, &root); err != nil {
		return "", fmt.Errorf("reading Jira's text format: %w", err)
	}
	return strings.TrimSpace(blocks(root.Content)), nil
}

func (n node) attr(name string) string {
	switch v := n.Attrs[name].(type) {
	case int:
		return strconv.Itoa(v)
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func isInline(n node) bool {
	switch n.Type {
	case "text", "hardBreak", "mention", "emoji", "status", "date", "inlineCard", "mediaInline", "inlineExtension", "placeholder":
		return true
	}
	return false
}

// blocks joins block nodes with a blank line. Runs of inline nodes count as one paragraph.
func blocks(nodes []node) string {
	var parts []string
	for i := 0; i < len(nodes); {
		var s string
		if isInline(nodes[i]) {
			j := i
			for j < len(nodes) && isInline(nodes[j]) {
				j++
			}
			s, i = paragraph(nodes[i:j]), j
		} else {
			s, i = block(nodes[i]), i+1
		}
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

func block(n node) string {
	switch n.Type {
	case "paragraph":
		return paragraph(n.Content)
	case "heading":
		level, _ := strconv.Atoi(n.attr("level"))
		title := strings.TrimSpace(strings.ReplaceAll(inline(n.Content), "\n", " "))
		title = headingEnd.ReplaceAllString(title, `$1\$2`) // a heading can be closed with more of them
		return strings.TrimSpace(strings.Repeat("#", min(max(level, 1), 6)) + " " + title)
	case "rule":
		return "---"
	case "codeBlock":
		return codeBlock(n)
	case "blockquote":
		return quote(blocks(n.Content))
	case "panel":
		kind := n.attr("panelType")
		if kind == "" {
			kind = "note"
		}
		title := "**" + strings.ToUpper(kind[:1]) + kind[1:] + ":**"
		if len(n.Content) > 0 && n.Content[0].Type != "paragraph" {
			return quote(title + "\n\n" + blocks(n.Content))
		}
		return quote(title + " " + blocks(n.Content))
	case "bulletList":
		return list(n.Content, func(int, node) string { return "- " })
	case "orderedList":
		start := 1
		if v, err := strconv.Atoi(n.attr("order")); err == nil {
			start = v
		}
		return list(n.Content, func(i int, _ node) string { return strconv.Itoa(start+i) + ". " })
	case "taskList", "decisionList":
		return list(n.Content, func(_ int, item node) string {
			switch {
			case item.Type == "decisionItem":
				return "- "
			case item.attr("state") == "DONE":
				return "- [x] "
			}
			return "- [ ] "
		})
	case "table":
		return table(n)
	case "expand", "nestedExpand":
		body := blocks(n.Content)
		if title := n.attr("title"); title != "" {
			return strings.TrimSpace("**" + escape(title) + "**\n\n" + body)
		}
		return body
	case "media":
		name := n.attr("alt")
		if name == "" {
			name = n.attr("url")
		}
		if name == "" {
			return "[attachment]"
		}
		return "[attachment: " + name + "]"
	case "blockCard", "embedCard":
		if url := n.attr("url"); url != "" {
			return url
		}
	}
	if len(n.Content) > 0 {
		return blocks(n.Content)
	}
	return "[" + n.Type + "]"
}

func quote(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight("> "+l, " ")
	}
	return strings.Join(lines, "\n")
}

func codeBlock(n node) string {
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(c.Text)
	}
	code := b.String()
	fence := "```"
	for strings.Contains(code, fence) {
		fence += "`"
	}
	return fence + n.attr("language") + "\n" + strings.TrimSuffix(code, "\n") + "\n" + fence
}

func list(items []node, marker func(int, node) string) string {
	var lines []string
	count := 0
	for _, item := range items {
		// Jira puts a nested task list beside its parent item, not inside it.
		if item.Type == "taskList" {
			lines = append(lines, indent(block(item), "  "))
			continue
		}
		m := marker(count, item)
		count++
		body := itemBody(item.Content)
		pad := strings.Repeat(" ", len(strings.TrimSuffix(strings.TrimSuffix(m, "[x] "), "[ ] ")))
		lines = append(lines, strings.TrimRight(m+strings.TrimPrefix(indent(body, pad), pad), " "))
	}
	return strings.Join(lines, "\n")
}

// itemBody is the inside of a list item, kept close together where Markdown allows.
func itemBody(content []node) string {
	if len(content) == 0 || isInline(content[0]) {
		return blocks(content)
	}
	var b strings.Builder
	prev := ""
	for _, n := range content {
		s := block(n)
		if s == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
			// Only these can follow a paragraph with no blank line between.
			close := n.Type == "bulletList" || n.Type == "taskList" || n.Type == "codeBlock" ||
				n.Type == "orderedList" && (n.attr("order") == "" || n.attr("order") == "1")
			if prev != "paragraph" || !close {
				b.WriteString("\n")
			}
		}
		b.WriteString(s)
		prev = n.Type
	}
	return b.String()
}

func indent(s, pad string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

func table(n node) string {
	var lines []string
	for i, row := range n.Content {
		cells := make([]string, len(row.Content))
		rule := make([]string, len(row.Content))
		for j, c := range row.Content {
			cells[j] = strings.ReplaceAll(strings.Join(strings.Fields(blocks(c.Content)), " "), "|", `\|`)
			rule[j] = "---"
		}
		lines = append(lines, "| "+strings.Join(cells, " | ")+" |")
		if i == 0 {
			lines = append(lines, "| "+strings.Join(rule, " | ")+" |")
		}
	}
	return strings.Join(lines, "\n")
}

var (
	headingEnd = regexp.MustCompile(`(^|\s)(#+)$`)
	// What starts a line and would make it something other than text: a heading, list
	// or quote, a checkbox, or the line under a heading or a table's first row.
	lineStart   = regexp.MustCompile(`(?m)^(#{1,6}(?:\s|$)|[-+](?:\s|$)|>|\[[ xX]\](?:\s|$)|=+$|[-:|][-:| ]*$)`)
	numberStart = regexp.MustCompile(`(?m)^(\d+)([.)](?:\s|$))`)
)

func paragraph(nodes []node) string {
	lines := strings.Split(strings.TrimSpace(inline(nodes)), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	s := strings.Join(slices.DeleteFunc(lines, func(l string) bool { return l == "" }), "\n")
	s = lineStart.ReplaceAllString(s, `\$1`)
	return numberStart.ReplaceAllString(s, `$1\$2`)
}

// inline writes text with its marks. Neighbours that share a mark go inside one pair of markers.
func inline(nodes []node) string {
	var b strings.Builder
	for i := 0; i < len(nodes); {
		m, ok := outerMark(nodes[i])
		if !ok {
			b.WriteString(inlineNode(nodes[i]))
			i++
			continue
		}
		var run []node
		for ; i < len(nodes) && hasMark(nodes[i], m); i++ {
			n := nodes[i]
			n.Marks = slices.DeleteFunc(slices.Clone(n.Marks), func(o mark) bool { return o.Type == m.Type })
			run = append(run, n)
		}
		b.WriteString(wrap(run, m))
	}
	return b.String()
}

var markers = map[string]string{"strong": "**", "em": "*", "strike": "~~"}

func outerMark(n node) (mark, bool) {
	for _, kind := range []string{"link", "strong", "em", "strike"} {
		for _, m := range n.Marks {
			if m.Type == kind && n.Type == "text" {
				return m, true
			}
		}
	}
	return mark{}, false
}

func hasMark(n node, m mark) bool {
	return n.Type == "text" && slices.ContainsFunc(n.Marks, func(o mark) bool {
		return o.Type == m.Type && o.Attrs["href"] == m.Attrs["href"]
	})
}

func wrap(run []node, m mark) string {
	if m.Type == "link" {
		return link(run, m)
	}
	// Markers only work touching the text, so spaces go outside them.
	s := inline(run)
	body := strings.Trim(s, " ")
	if body == "" {
		return s
	}
	lead, trail, _ := strings.Cut(s, body)
	return lead + markers[m.Type] + body + markers[m.Type] + trail
}

// bareLink is an address that's recognised without any markers around it.
var bareLink = regexp.MustCompile(`^https?://[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+(/[^\s<>()\[\]*~|` + "`" + `\\&]*)?$`)
var bareEmail = regexp.MustCompile(`^[A-Za-z0-9]+([.-][A-Za-z0-9]+)*@[A-Za-z0-9]+(\.[A-Za-z0-9]+)+$`)

func link(run []node, m mark) string {
	href, _ := m.Attrs["href"].(string)
	plain := ""
	for _, n := range run {
		plain += n.Text
	}
	if len(run) == 1 && len(run[0].Marks) == 0 {
		switch {
		case plain == href && bareLink.MatchString(href) && !strings.ContainsAny(href[len(href)-1:], ".,:;!?'\"_"),
			"mailto:"+plain == href && bareEmail.MatchString(plain):
			return plain
		}
	}
	s := strings.ReplaceAll(inline(run), "\n", " ")
	body := strings.Trim(s, " ")
	if body == "" {
		return s
	}
	lead, trail, _ := strings.Cut(s, body)
	if strings.ContainsAny(href, " ()<>") {
		href = "<" + strings.NewReplacer("<", "%3C", ">", "%3E").Replace(href) + ">"
	}
	return lead + "[" + brackets(body) + "](" + href + ")" + trail
}

// brackets escapes the ones that would end a link's text early.
func brackets(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteByte(s[i])
			if i++; i == len(s) {
				return b.String()
			}
		case '[', ']':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func inlineNode(n node) string {
	switch n.Type {
	case "text":
		if slices.ContainsFunc(n.Marks, func(m mark) bool { return m.Type == "code" }) {
			return codeSpan(n.Text)
		}
		return escape(n.Text)
	case "hardBreak":
		return "\n"
	case "mention":
		name := n.attr("text")
		if name == "" {
			name = n.attr("id")
		}
		return "@" + strings.TrimPrefix(name, "@")
	case "emoji":
		if t := n.attr("text"); t != "" {
			return t
		}
		return n.attr("shortName")
	case "status":
		return "[" + n.attr("text") + "]"
	case "date":
		ms, err := strconv.ParseInt(n.attr("timestamp"), 10, 64)
		if err != nil {
			return "[date]"
		}
		return time.UnixMilli(ms).UTC().Format(time.DateOnly)
	case "inlineCard":
		if url := n.attr("url"); url != "" {
			return url
		}
		return "[link]"
	}
	return strings.TrimSpace(block(n))
}

func codeSpan(s string) string {
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	if len(fence) > 1 {
		return fence + " " + s + " " + fence
	}
	body := strings.Trim(s, " ")
	if body == "" {
		return s
	}
	lead, trail, _ := strings.Cut(s, body)
	return lead + fence + body + fence + trail
}

var angleEmail = regexp.MustCompile(`^<[^\s<>]+@[^\s<>]+>`)

// escape protects characters Markdown would act on, leaving alone the ones it
// wouldn't: an asterisk between spaces, or an underscore inside a word.
func escape(s string) string {
	var b strings.Builder
	r := []rune(s)
	at := func(i int) rune {
		if i < 0 || i >= len(r) {
			return 0
		}
		return r[i]
	}
	space := func(i int) bool { return at(i) == ' ' }
	// inWord says whether a run of underscores has a letter or digit on both sides.
	inWord := func(i int) bool {
		a, b := i, i
		for at(a) == '_' {
			a--
		}
		for at(b) == '_' {
			b++
		}
		word := func(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) }
		return word(at(a)) && word(at(b))
	}
	for i, c := range r {
		alone := space(i-1) && space(i+1)
		next := at(i + 1)
		special := false
		switch c {
		case '`':
			special = true
		case '*', '~':
			special = !alone
		case '_':
			special = !alone && !inWord(i)
		case '\\':
			special = next == 0 || next < 128 && isPunct(byte(next))
		case ']':
			special = next == '(' || next == '[' || next == ':'
		case '<':
			special = next == '/' || next == '!' || next == '?' || unicode.IsLetter(next) || angleEmail.MatchString(string(r[i:]))
		case '&':
			special = entity.MatchString(string(r[i:]))
		}
		if special {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}
