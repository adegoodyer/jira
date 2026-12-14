// Package adf turns the Atlassian Document Format, which Jira keeps descriptions
// and comments in, into Markdown.
package adf

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type node struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []mark         `json:"marks"`
	Content []node         `json:"content"`
}

type mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs"`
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
		return strings.Repeat("#", min(max(level, 1), 6)) + " " + inline(n.Content)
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
		return quote("**" + strings.ToUpper(kind[:1]) + kind[1:] + ":** " + blocks(n.Content))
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
		body := strings.ReplaceAll(blocks(item.Content), "\n\n", "\n")
		pad := strings.Repeat(" ", len(strings.TrimSuffix(strings.TrimSuffix(m, "[x] "), "[ ] ")))
		lines = append(lines, m+strings.TrimPrefix(indent(body, pad), pad))
	}
	return strings.Join(lines, "\n")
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

var lineStart = regexp.MustCompile(`(?m)^(\s*)(#{1,6}\s|[-+>]\s|-{3,}$)`)
var numberStart = regexp.MustCompile(`(?m)^(\s*\d+)([.)]\s)`)

func paragraph(nodes []node) string {
	s := strings.TrimSpace(inline(nodes))
	if len(nodes) == 0 || nodes[0].Type != "text" {
		return s
	}
	s = lineStart.ReplaceAllString(s, `$1\$2`)
	return numberStart.ReplaceAllString(s, `$1\$2`)
}

func inline(nodes []node) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			b.WriteString(marked(n))
		case "hardBreak":
			b.WriteString("\n")
		case "mention":
			name := n.attr("text")
			if name == "" {
				name = n.attr("id")
			}
			b.WriteString("@" + strings.TrimPrefix(name, "@"))
		case "emoji":
			if t := n.attr("text"); t != "" {
				b.WriteString(t)
			} else {
				b.WriteString(n.attr("shortName"))
			}
		case "status":
			b.WriteString("[" + n.attr("text") + "]")
		case "date":
			ms, err := strconv.ParseInt(n.attr("timestamp"), 10, 64)
			if err != nil {
				b.WriteString("[date]")
				continue
			}
			b.WriteString(time.UnixMilli(ms).UTC().Format(time.DateOnly))
		case "inlineCard":
			if url := n.attr("url"); url != "" {
				b.WriteString(url)
			} else {
				b.WriteString("[link]")
			}
		default:
			b.WriteString(strings.TrimSpace(block(n)))
		}
	}
	return b.String()
}

func marked(n node) string {
	// Emphasis markers only work touching the text, so spaces go outside them.
	body := strings.Trim(n.Text, " ")
	if body == "" {
		return n.Text
	}
	lead, trail, _ := strings.Cut(n.Text, body)
	code, href := false, ""
	for _, m := range n.Marks {
		switch m.Type {
		case "code":
			code = true
		case "link":
			href, _ = m.Attrs["href"].(string)
		}
	}
	s := body
	switch {
	case code && strings.Contains(body, "`"):
		s = "`` " + body + " ``"
	case code:
		s = "`" + body + "`"
	case href != body:
		s = escape(body)
	}
	for _, m := range n.Marks {
		switch m.Type {
		case "strong":
			s = "**" + s + "**"
		case "em":
			s = "*" + s + "*"
		case "strike":
			s = "~~" + s + "~~"
		}
	}
	if href != "" && href != body {
		s = "[" + s + "](" + href + ")"
	}
	return lead + s + trail
}

// escape protects characters Markdown would act on, leaving alone the ones it
// wouldn't: an asterisk between spaces, or an underscore inside a word.
func escape(s string) string {
	var b strings.Builder
	r := []rune(s)
	space := func(i int) bool { return i < 0 || i >= len(r) || r[i] == ' ' || r[i] == '\n' }
	word := func(i int) bool {
		return i >= 0 && i < len(r) && (r[i] == '_' || r[i] >= '0' && r[i] <= '9' || r[i] >= 'A' && r[i] <= 'Z' || r[i] >= 'a' && r[i] <= 'z' || r[i] > 127)
	}
	for i, c := range r {
		alone := space(i-1) && space(i+1)
		switch {
		case c == '`',
			c == '*' && !alone,
			c == '_' && !alone && (!word(i-1) || !word(i+1)),
			c == '\\' && i+1 < len(r) && strings.ContainsRune("\\`*_[]#+-.!|>", r[i+1]),
			c == ']' && i+1 < len(r) && r[i+1] == '(':
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}
