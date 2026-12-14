package adf

import (
	"strings"
	"testing"
)

func doc(content string) string { return `{"type":"doc","version":1,"content":[` + content + `]}` }
func para(content string) string {
	return `{"type":"paragraph","content":[` + content + `]}`
}
func text(s string, marks ...string) string {
	m := ""
	if len(marks) > 0 {
		m = `,"marks":[` + strings.Join(marks, ",") + `]`
	}
	return `{"type":"text","text":"` + s + `"` + m + `}`
}
func item(content string) string { return `{"type":"listItem","content":[` + content + `]}` }

func TestMarkdown(t *testing.T) {
	strong, em, code := `{"type":"strong"}`, `{"type":"em"}`, `{"type":"code"}`
	link := `{"type":"link","attrs":{"href":"https://example.com/a"}}`
	for name, tc := range map[string]struct{ in, want string }{
		"empty":      {doc(``), ""},
		"null":       {`null`, ""},
		"paragraphs": {doc(para(text("One")) + "," + para(text("Two"))), "One\n\nTwo"},
		"marks":      {doc(para(text("a ") + "," + text("b", strong) + "," + text(" c ") + "," + text("d", em) + "," + text(" e ") + "," + text("f", code))), "a **b** c *d* e `f`"},
		// Markdown ignores emphasis markers that touch a space on the inside.
		"space inside marks": {doc(para(text("bold ", strong) + "," + text("then plain"))), "**bold** then plain"},
		"link":               {doc(para(text("docs", link))), "[docs](https://example.com/a)"},
		"bare link":          {doc(para(text("https://example.com/a", link))), "https://example.com/a"},
		"heading":            {doc(`{"type":"heading","attrs":{"level":2},"content":[` + text("Steps") + `]}`), "## Steps"},
		"hard break":         {doc(para(text("one") + `,{"type":"hardBreak"},` + text("two"))), "one\ntwo"},
		"code block": {doc(`{"type":"codeBlock","attrs":{"language":"go"},"content":[` + text(`a := *b\n_c_`) + `]}`),
			"```go\na := *b\n_c_\n```"},
		"code block holding a fence": {doc(`{"type":"codeBlock","content":[` + text("```") + `]}`), "````\n```\n````"},
		"nested lists": {doc(`{"type":"bulletList","content":[` + item(para(text("a"))+`,{"type":"orderedList","content":[`+item(para(text("x")))+","+item(para(text("y")))+`]}`) + "," + item(para(text("b"))) + `]}`),
			"- a\n  1. x\n  2. y\n- b"},
		"ordered list start": {doc(`{"type":"orderedList","attrs":{"order":9},"content":[` + item(para(text("a"))) + "," + item(para(text("b"))) + `]}`), "9. a\n10. b"},
		"task list": {doc(`{"type":"taskList","content":[{"type":"taskItem","attrs":{"state":"DONE"},"content":[` + text("a") + `]},{"type":"taskItem","attrs":{"state":"TODO"},"content":[` + text("b") + `]}]}`),
			"- [x] a\n- [ ] b"},
		"quote": {doc(`{"type":"blockquote","content":[` + para(text("a")) + "," + para(text("b")) + `]}`), "> a\n>\n> b"},
		"panel": {doc(`{"type":"panel","attrs":{"panelType":"warning"},"content":[` + para(text("Careful")) + `]}`), "> **Warning:** Careful"},
		"table": {doc(`{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[` + para(text("A")) + `]},{"type":"tableHeader","content":[` + para(text("B")) + `]}]},{"type":"tableRow","content":[{"type":"tableCell","content":[` + para(text("1|2")) + `]},{"type":"tableCell","content":[` + para(text("x")) + "," + para(text("y")) + `]}]}]}`),
			"| A | B |\n| --- | --- |\n| 1\\|2 | x y |"},
		"mention, emoji, status, date, card": {doc(para(`{"type":"mention","attrs":{"id":"1","text":"@Ada"}},` + text(" ") + `,{"type":"emoji","attrs":{"shortName":":tada:","text":"🎉"}},` + text(" ") + `,{"type":"status","attrs":{"text":"LIVE"}},` + text(" ") + `,{"type":"date","attrs":{"timestamp":"1767225600000"}},` + text(" ") + `,{"type":"inlineCard","attrs":{"url":"https://example.com/x"}}`)),
			"@Ada 🎉 [LIVE] 2026-01-01 https://example.com/x"},
		"media":  {doc(`{"type":"mediaSingle","content":[{"type":"media","attrs":{"type":"file","id":"1","alt":"graph.png"}}]}`), "[attachment: graph.png]"},
		"rule":   {doc(para(text("a")) + `,{"type":"rule"},` + para(text("b"))), "a\n\n---\n\nb"},
		"expand": {doc(`{"type":"expand","attrs":{"title":"Logs"},"content":[` + para(text("x")) + `]}`), "**Logs**\n\nx"},
		// Text that only looks like Markdown has to survive being read as Markdown.
		"escapes":                       {doc(para(text("*not bold* snake_case 5 * 3 `x`"))), "\\*not bold\\* snake_case 5 * 3 \\`x\\`"},
		"escapes line start":            {doc(para(text("# not a heading")) + "," + para(text("1. not a list"))), "\\# not a heading\n\n1\\. not a list"},
		"unknown block keeps its text":  {doc(`{"type":"futureThing","content":[` + para(text("kept")) + `]}`), "kept"},
		"unknown leaf says what it was": {doc(`{"type":"extension","attrs":{"extensionKey":"chart"}}`), "[extension]"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Markdown([]byte(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestMarkdownRejectsOtherJSON(t *testing.T) {
	if _, err := Markdown([]byte(`[1]`)); err == nil {
		t.Error("want an error")
	}
}
