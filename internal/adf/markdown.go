package adf

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/v2"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	east "github.com/yuin/goldmark/v2/extension/ast"
	gtext "github.com/yuin/goldmark/v2/text"
)

var parser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

// FromMarkdown converts Markdown to a document. Something Jira has no place for, such
// as a table inside a list, is an error rather than a change nobody asked for.
func FromMarkdown(md string) (json.RawMessage, error) {
	nodes, err := parseBlocks(md)
	if err != nil {
		return nil, err
	}
	return document(nodes)
}

func document(content []json.RawMessage) (json.RawMessage, error) {
	if content == nil {
		content = []json.RawMessage{}
	}
	return json.Marshal(map[string]any{"type": "doc", "version": 1, "content": content})
}

// parseBlocks returns each top-level block of the document.
func parseBlocks(md string) ([]json.RawMessage, error) {
	src := []byte(strings.ReplaceAll(md, "\r\n", "\n"))
	b := &builder{src: src}
	nodes := b.blocks(parser.Parse(gtext.NewReader(src)), "")
	if b.err != nil {
		return nil, b.err
	}
	var out []json.RawMessage
	for _, n := range nodes {
		raw, err := json.Marshal(n)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}

type builder struct {
	src []byte
	err error
	ids int
}

func (b *builder) refuse(what, where string) {
	if b.err == nil {
		b.err = fmt.Errorf("Jira can't hold %s inside %s", what, where) //nolint:staticcheck // Jira is a name
	}
}

// id is for nodes that need one. It only has to be unique in the document.
func (b *builder) id() string {
	b.ids++
	return strconv.Itoa(b.ids)
}

// blocks converts the children of a block. in is what they're inside: "", "a list", "a quote" or "a panel".
func (b *builder) blocks(parent ast.Node, in string) []node {
	var out []node
	for c := parent.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Paragraph, *ast.TextBlock:
			if p := b.inline(c, nil); len(p) > 0 {
				out = append(out, node{Type: "paragraph", Content: p})
			}
		case *ast.Heading:
			if in == "" || in == "a panel" {
				out = append(out, node{Type: "heading", Attrs: map[string]any{"level": c.Level}, Content: b.inline(c, nil)})
			} else {
				out = append(out, node{Type: "paragraph", Content: b.inline(c, []mark{{Type: "strong"}})})
			}
		case *ast.ThematicBreak:
			if in != "" && in != "a panel" {
				b.refuse("a line", in)
			}
			out = append(out, node{Type: "rule"})
		case *ast.FencedCodeBlock:
			out = append(out, b.code(c, string(c.Language(b.src))))
		case *ast.CodeBlock:
			out = append(out, b.code(c, ""))
		case *ast.HTMLBlock:
			out = append(out, b.html(c)...)
		case *ast.Blockquote:
			if in != "" { // quotes can't be nested, so this one joins what it's in
				out = append(out, b.blocks(c, in)...)
				continue
			}
			if p, ok := b.panel(c); ok {
				out = append(out, p)
			} else if q := b.blocks(c, "a quote"); len(q) > 0 {
				out = append(out, node{Type: "blockquote", Content: q})
			}
		case *ast.List:
			out = append(out, b.list(c, in))
		case *east.Table:
			if in != "" {
				b.refuse("a table", in)
			}
			out = append(out, b.table(c))
		case *ast.LinkReferenceDefinition:
			// The links that use it have its address already.
		default:
			b.refuse("a "+c.Kind().String(), "a description")
		}
	}
	return out
}

func (b *builder) lines(n ast.Node) string {
	var s strings.Builder
	for i := range n.Lines().Len() {
		l := n.Lines().At(i)
		s.Write(l.Value(b.src))
	}
	return strings.TrimSuffix(s.String(), "\n")
}

func (b *builder) code(n ast.Node, language string) node {
	out := node{Type: "codeBlock"}
	if language != "" {
		out.Attrs = map[string]any{"language": language}
	}
	if s := b.lines(n); s != "" {
		out.Content = []node{{Type: "text", Text: s}}
	}
	return out
}

// html keeps the text of an HTML block as it was written.
func (b *builder) html(n *ast.HTMLBlock) []node {
	s := b.lines(n)
	if n.HasClosure() {
		s += "\n" + strings.TrimSuffix(string(n.ClosureLine.Value(b.src)), "\n")
	}
	var p []node
	for l := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		if len(p) > 0 {
			p = append(p, node{Type: "hardBreak"})
		}
		if l = strings.TrimSpace(l); l != "" {
			p = append(p, node{Type: "text", Text: l})
		}
	}
	return []node{{Type: "paragraph", Content: p}}
}

var panels = []string{"info", "note", "warning", "success", "error"}

// panel recognises a quote that starts with a bold "Info:" or similar, which is how panels are shown.
func (b *builder) panel(q *ast.Blockquote) (node, bool) {
	content := b.blocks(q, "a panel")
	if len(content) == 0 || content[0].Type != "paragraph" || len(content[0].Content) == 0 {
		return node{}, false
	}
	first := content[0].Content[0]
	name, isName := strings.CutSuffix(strings.ToLower(first.Text), ":")
	if !isName || !slices.Contains(panels, name) || len(first.Marks) != 1 || first.Marks[0].Type != "strong" {
		return node{}, false
	}
	rest := content[0].Content[1:]
	if len(rest) > 0 && rest[0].Type == "hardBreak" {
		rest = rest[1:]
	} else if len(rest) > 0 {
		rest[0].Text = strings.TrimLeft(rest[0].Text, " ")
		if rest[0].Type == "text" && rest[0].Text == "" {
			rest = rest[1:]
		}
	}
	if content[0].Content = rest; len(rest) == 0 && len(content) > 1 {
		content = content[1:]
	}
	return node{Type: "panel", Attrs: map[string]any{"panelType": name}, Content: content}, true
}

func (b *builder) list(l *ast.List, in string) node {
	if tasks, ok := b.tasks(l); ok && in != "a quote" {
		return tasks
	}
	out := node{Type: "bulletList"}
	if l.IsOrdered() {
		out = node{Type: "orderedList", Attrs: map[string]any{"order": l.Start}}
	}
	for c := l.FirstChild(); c != nil; c = c.NextSibling() {
		content := b.blocks(c, "a list")
		if len(content) == 0 || content[0].Type != "paragraph" && content[0].Type != "codeBlock" {
			content = slices.Insert(content, 0, node{Type: "paragraph"})
		}
		out.Content = append(out.Content, node{Type: "listItem", Content: content})
	}
	return out
}

// tasks converts a list where every item is a task. In Jira a task holds one line of
// text, so a list with more than that in an item stays an ordinary one.
func (b *builder) tasks(l *ast.List) (node, bool) {
	if l.IsOrdered() || !onlyTasks(l) {
		return node{}, false
	}
	out := node{Type: "taskList", Attrs: map[string]any{"localId": b.id()}}
	for c := l.FirstChild(); c != nil; c = c.NextSibling() {
		first := c.FirstChild()
		box := first.FirstChild().(*east.TaskCheckBox)
		state := "TODO"
		if box.IsChecked {
			state = "DONE"
		}
		item := node{Type: "taskItem", Attrs: map[string]any{"localId": b.id(), "state": state}, Content: b.inline(first, nil)}
		out.Content = append(out.Content, item)
		if nested, ok := first.NextSibling().(*ast.List); ok {
			inner, _ := b.tasks(nested)
			out.Content = append(out.Content, inner)
		}
	}
	return out, true
}

func onlyTasks(l *ast.List) bool {
	for c := l.FirstChild(); c != nil; c = c.NextSibling() {
		first := c.FirstChild()
		if first == nil || first.FirstChild() == nil {
			return false
		}
		if _, ok := first.FirstChild().(*east.TaskCheckBox); !ok {
			return false
		}
		if next := first.NextSibling(); next != nil {
			nested, ok := next.(*ast.List)
			if !ok || nested.IsOrdered() || next.NextSibling() != nil || !onlyTasks(nested) {
				return false
			}
		}
	}
	return true
}

func (b *builder) table(t *east.Table) node {
	out := node{Type: "table"}
	for r := t.FirstChild(); r != nil; r = r.NextSibling() {
		kind := "tableCell"
		if _, ok := r.(*east.TableHeader); ok {
			kind = "tableHeader"
		}
		row := node{Type: "tableRow"}
		for c := r.FirstChild(); c != nil; c = c.NextSibling() {
			row.Content = append(row.Content, node{Type: kind, Content: []node{{Type: "paragraph", Content: b.inline(c, nil)}}})
		}
		out.Content = append(out.Content, row)
	}
	return out
}

// markOrder is the order marks are written in, so equal text gives equal documents.
var markOrder = []string{"link", "strong", "em", "strike", "code"}

// inline converts the text inside a block.
func (b *builder) inline(parent ast.Node, marks []mark) []node {
	var out []node
	add := func(s string, marks []mark) {
		s = strings.ReplaceAll(s, "\n", " ")
		if s == "" {
			return
		}
		if slices.ContainsFunc(marks, func(m mark) bool { return m.Type == "code" }) {
			marks = slices.DeleteFunc(slices.Clone(marks), func(m mark) bool { return m.Type != "code" && m.Type != "link" })
		}
		if n := len(out); n > 0 && out[n-1].Type == "text" && sameMarks(out[n-1].Marks, marks) {
			out[n-1].Text += s
			return
		}
		out = append(out, node{Type: "text", Text: s, Marks: marks})
	}
	with := func(m mark) []mark {
		all := slices.DeleteFunc(slices.Clone(marks), func(o mark) bool { return o.Type == m.Type })
		all = append(all, m)
		slices.SortFunc(all, func(a, b mark) int { return slices.Index(markOrder, a.Type) - slices.Index(markOrder, b.Type) })
		return all
	}
	link := func(url string) mark { return mark{Type: "link", Attrs: map[string]any{"href": url}} }
	join := func(nodes []node) {
		for _, n := range nodes {
			if n.Type == "text" {
				add(n.Text, n.Marks)
			} else {
				out = append(out, n)
			}
		}
	}
	for c := parent.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			add(unescape(string(c.Segment.Value(b.src))), marks)
			if c.SoftLineBreak() || c.HardLineBreak() {
				out = append(out, node{Type: "hardBreak"})
			}
		case *ast.String:
			add(string(c.Value), marks)
		case *ast.CodeSpan:
			var s strings.Builder
			for t := c.FirstChild(); t != nil; t = t.NextSibling() {
				switch t := t.(type) {
				case *ast.Text:
					s.Write(t.Segment.Value(b.src))
				case *ast.String:
					s.Write(t.Value)
				}
			}
			add(s.String(), with(mark{Type: "code"}))
		case *ast.Emphasis:
			kind := "em"
			if c.Level == 2 {
				kind = "strong"
			}
			join(b.inline(c, with(mark{Type: kind})))
		case *east.Strikethrough:
			join(b.inline(c, with(mark{Type: "strike"})))
		case *ast.Link:
			join(b.inline(c, with(link(unescape(string(c.Destination))))))
		case *ast.Image:
			url := unescape(string(c.Destination))
			if c.FirstChild() == nil {
				add(url, with(link(url)))
			} else {
				join(b.inline(c, with(link(url))))
			}
		case *ast.AutoLink:
			url := unescape(string(c.URL(b.src)))
			if c.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(url), "mailto:") {
				url = "mailto:" + url
			}
			add(unescape(string(c.Label(b.src))), with(link(url)))
		case *ast.RawHTML:
			var s strings.Builder
			for i := range c.Segments.Len() {
				seg := c.Segments.At(i)
				s.Write(seg.Value(b.src))
			}
			if t := strings.ToLower(strings.ReplaceAll(s.String(), " ", "")); t == "<br>" || t == "<br/>" {
				out = append(out, node{Type: "hardBreak"})
			} else {
				add(s.String(), marks)
			}
		case *east.TaskCheckBox:
			if len(out) > 0 || !inTask(c) {
				box := "[ ] "
				if c.IsChecked {
					box = "[x] "
				}
				add(box, marks)
			}
		default:
			b.refuse("a "+c.Kind().String(), "text")
		}
	}
	return out
}

// inTask says whether a checkbox belongs to a list of tasks, and not one that only has some.
func inTask(c ast.Node) bool {
	l, ok := c.Parent().Parent().Parent().(*ast.List)
	return ok && !l.IsOrdered() && onlyTasks(l)
}

func sameMarks(a, b []mark) bool {
	return slices.EqualFunc(a, b, func(x, y mark) bool { return x.Type == y.Type && x.Attrs["href"] == y.Attrs["href"] })
}

var entity = regexp.MustCompile(`^&(#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)

// unescape undoes backslashes and entities such as &amp; in one pass, so one can protect the other.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isPunct(s[i+1]) {
			i++
		} else if s[i] == '&' {
			if m := entity.FindString(s[i:]); m != "" {
				b.WriteString(html.UnescapeString(m))
				i += len(m) - 1
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isPunct(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

// Edit converts Markdown that started as old, shown by Markdown. Blocks that are still
// the same keep their original form, so what Markdown can't show isn't lost from them.
// lost names what was in the blocks that did change or go.
func Edit(old []byte, md string) (doc json.RawMessage, lost []string, err error) {
	var before struct{ Content []json.RawMessage }
	if err := json.Unmarshal(old, &before); err != nil {
		return nil, nil, fmt.Errorf("reading Jira's text format: %w", err)
	}
	type original struct {
		raw   json.RawMessage
		node  node
		forms []string // what its Markdown parses to
		used  bool
	}
	var originals []*original
	for _, raw := range before.Content {
		o := &original{raw: raw}
		if err := json.Unmarshal(raw, &o.node); err != nil {
			return nil, nil, err
		}
		parsed, perr := parseBlocks(strings.TrimSpace(blocks([]node{o.node})))
		for _, p := range parsed {
			o.forms = append(o.forms, withoutIDs(p))
		}
		if perr != nil {
			o.forms = nil // it can only be matched by its absence
		}
		originals = append(originals, o)
	}
	parsed, err := parseBlocks(md)
	if err != nil {
		return nil, nil, err
	}
	forms := make([]string, len(parsed))
	for i, p := range parsed {
		forms[i] = withoutIDs(p)
	}
	var content []json.RawMessage
	next := 0 // look onwards from the last match first, so repeated blocks stay in order
	for i := 0; i < len(parsed); {
		match := -1
		for k := range originals {
			j := (next + k) % len(originals)
			o := originals[j]
			if !o.used && len(o.forms) > 0 && len(forms)-i >= len(o.forms) && slices.Equal(o.forms, forms[i:i+len(o.forms)]) {
				match = j
				break
			}
		}
		if match < 0 {
			content = append(content, parsed[i])
			i++
			continue
		}
		o := originals[match]
		o.used, next = true, match+1
		content = append(content, o.raw)
		i += len(o.forms)
	}
	for _, o := range originals {
		if !o.used {
			o.node.special(func(what string) { lost = append(lost, what) })
		}
	}
	slices.Sort(lost)
	doc, err = document(content)
	return doc, slices.Compact(lost), err
}

var localID = regexp.MustCompile(`"localId":"[^"]*"`)

// withoutIDs is a block in a form that can be compared: task IDs depend on what came before them.
func withoutIDs(raw json.RawMessage) string { return localID.ReplaceAllString(string(raw), "") }

// specialNodes and specialMarks are what Markdown can't show.
var specialNodes = map[string]string{
	"mention": "a mention", "status": "a status label", "date": "a date",
	"media": "an attachment", "mediaInline": "an attachment",
	"expand": "an expandable section", "nestedExpand": "an expandable section",
	"layoutSection": "columns", "decisionList": "a decision",
	"blockCard": "a link preview", "embedCard": "a link preview",
	"extension": "a macro", "bodiedExtension": "a macro", "inlineExtension": "a macro",
}

var specialMarks = map[string]string{
	"textColor": "coloured text", "backgroundColor": "highlighted text", "underline": "underlined text",
	"subsup": "superscript or subscript", "annotation": "an inline comment", "alignment": "alignment", "indentation": "indentation",
}

var plainNodes = strings.Fields("paragraph heading rule codeBlock blockquote panel bulletList orderedList listItem taskList taskItem " +
	"table tableRow tableHeader tableCell text hardBreak emoji inlineCard mediaSingle mediaGroup layoutColumn decisionItem")

func (n node) special(found func(string)) {
	if what := specialNodes[n.Type]; what != "" {
		found(what)
	} else if !slices.Contains(plainNodes, n.Type) {
		found("something called " + n.Type)
	}
	for _, m := range n.Marks {
		if what := specialMarks[m.Type]; what != "" {
			found(what)
		}
	}
	switch n.Type {
	case "panel":
		if !slices.Contains(panels, n.attr("panelType")) {
			found("a custom panel")
		}
	case "table":
		if !plainTable(n) {
			found("table formatting")
		}
	}
	for _, c := range n.Content {
		c.special(found)
	}
}

// plainTable says whether a table is only a heading row and cells with one line of text.
func plainTable(t node) bool {
	for i, row := range t.Content {
		for _, c := range row.Content {
			span := func(name string) bool { v := c.attr(name); return v != "" && v != "1" }
			if (c.Type == "tableHeader") != (i == 0) || span("colspan") || span("rowspan") || c.attr("background") != "" || len(c.Content) > 1 {
				return false
			}
			if len(c.Content) == 1 && (c.Content[0].Type != "paragraph" ||
				slices.ContainsFunc(c.Content[0].Content, func(n node) bool { return n.Type == "hardBreak" })) {
				return false
			}
		}
	}
	return true
}
