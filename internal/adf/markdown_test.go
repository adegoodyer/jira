package adf

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

func parse(t *testing.T, md string) string {
	t.Helper()
	b, err := FromMarkdown(md)
	if err != nil {
		t.Fatalf("%q: %v", md, err)
	}
	if err := jiratest.CheckADF(b); err != nil {
		t.Fatalf("Jira would refuse %q: %v\n%s", md, err, b)
	}
	return string(b)
}

func TestFromMarkdown(t *testing.T) {
	strong, em, code := `{"type":"strong"}`, `{"type":"em"}`, `{"type":"code"}`
	link := `{"type":"link","attrs":{"href":"https://example.com/a_b"}}`
	for name, tc := range map[string]struct{ in, want string }{
		"empty":      {"", doc("")},
		"paragraphs": {"One\n\nTwo", doc(para(text("One")) + "," + para(text("Two")))},
		// As in a comment on GitHub, and so that what's shown can be put back.
		"line break":               {"one\ntwo", doc(para(text("one") + `,{"type":"hardBreak"},` + text("two")))},
		"marks":                    {"a **b** *c* ~~d~~ `e`", doc(para(text("a ") + "," + text("b", strong) + "," + text(" ") + "," + text("c", em) + "," + text(" ") + "," + text("d", `{"type":"strike"}`) + "," + text(" ") + "," + text("e", code)))},
		"code keeps only itself":   {"**a `b`**", doc(para(text("a ", strong) + "," + text("b", code)))},
		"links":                    {"[x](https://example.com/a_b) https://example.com/a_b", doc(para(text("x", link) + "," + text(" ") + "," + text("https://example.com/a_b", link)))},
		"escapes":                  {`\*a\* &amp; \&amp; <b>`, doc(para(text(`*a* & &amp; <b>`)))},
		"image becomes a link":     {"![graph](https://example.com/a_b)", doc(para(text("graph", link)))},
		"heading":                  {"## Steps", doc(`{"type":"heading","attrs":{"level":2},"content":[` + text("Steps") + `]}`)},
		"code block":               {"```go\na\n\nb\n```", doc(`{"type":"codeBlock","attrs":{"language":"go"},"content":[` + text(`a\n\nb`) + `]}`)},
		"list with a nested list":  {"- a\n  1. x\n- b", doc(`{"type":"bulletList","content":[` + item(para(text("a"))+`,{"type":"orderedList","attrs":{"order":1},"content":[`+item(para(text("x")))+`]}`) + "," + item(para(text("b"))) + `]}`)},
		"list from 3":              {"3. a", doc(`{"type":"orderedList","attrs":{"order":3},"content":[` + item(para(text("a"))) + `]}`)},
		"tasks":                    {"- [x] a\n- [ ] b", doc(`{"type":"taskList","attrs":{"localId":"1"},"content":[{"type":"taskItem","attrs":{"localId":"2","state":"DONE"},"content":[` + text("a") + `]},{"type":"taskItem","attrs":{"localId":"3","state":"TODO"},"content":[` + text("b") + `]}]}`)},
		"quote":                    {"> a", doc(`{"type":"blockquote","content":[` + para(text("a")) + `]}`)},
		"panel":                    {"> **Warning:** Careful", doc(`{"type":"panel","attrs":{"panelType":"warning"},"content":[` + para(text("Careful")) + `]}`)},
		"heading in a quote":       {"> # a", doc(`{"type":"blockquote","content":[` + para(text("a", strong)) + `]}`)},
		"rule":                     {"a\n\n---", doc(para(text("a")) + `,{"type":"rule"}`)},
		"image without words":      {"![](https://example.com/a_b)", doc(para(text("https://example.com/a_b", link)))},
		"email":                    {"<me@example.com>", doc(para(text("me@example.com", `{"type":"link","attrs":{"href":"mailto:me@example.com"}}`)))},
		"escape before a break":    {"a\\\\\\\nb", doc(para(text(`a\\`) + `,{"type":"hardBreak"},` + text("b")))},
		"some items are tasks":     {"- [x] a\n- b", doc(`{"type":"bulletList","content":[` + item(para(text("[x] a"))) + "," + item(para(text("b"))) + `]}`)},
		"no spaces before a table": {"a  \n| A |\n| --- |", doc(para(text("a")) + `,{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[` + para(text("A")) + `]}]}]}`)},
		"table":                    {"| A |\n| --- |\n| 1 |", doc(`{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[` + para(text("A")) + `]}]},{"type":"tableRow","content":[{"type":"tableCell","content":[` + para(text("1")) + `]}]}]}`)},
	} {
		t.Run(name, func(t *testing.T) {
			var got, want any
			_ = json.Unmarshal([]byte(parse(t, tc.in)), &got)
			_ = json.Unmarshal([]byte(tc.want), &want)
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(want)
			if string(g) != string(w) {
				t.Errorf("got  %s\nwant %s", g, w)
			}
		})
	}
}

func TestFromMarkdownRefusesWhatJiraCannotHold(t *testing.T) {
	_, err := FromMarkdown("- a\n\n  | A |\n  | --- |\n  | 1 |")
	if err == nil || !strings.Contains(err.Error(), "table inside a list") {
		t.Errorf("got %v", err)
	}
}

var samples = []string{
	"# T\n\npara *one* **two** `x` ~~y~~\nsecond line\n\n- a\n- b\n\n  second paragraph\n  - c\n    1. d\n- e\n\n3. x\n4. y",
	"- a\n  ```\n  x\n\n  y\n  ```\n- b",
	"- a\n\n  3. starts at three",
	"> **Info:** hello\n>\n> - one\n> - two",
	"> **Error:**\n>\n> - list first",
	"> quoted\n>\n> ```sh\n> ls\n> ```",
	"- [x] a\n  - [ ] b\n- [ ] c",
	"- [ ] only some\n- are tasks",
	"| A | B |\n| --- | --- |\n| 1\\|2 | `a` |\n|  | x |",
	"[x](https://example.com/a(b)c) <https://example.com> a@example.com",
	"***both*** and **bold *inner***",
	"<div>\nhtml\n</div>",
	"- \n- b",
	"1) a",
	"| A |\n| --- |",
	"> > nested",
	"- > quote in a list",
	"---",
	"a\\\nb",
	"text\n===",
}

// What's shown has to come back as the same document, or editing one line would change others.
func TestRoundTrip(t *testing.T) {
	for _, md := range samples {
		first := parse(t, md)
		shown, err := Markdown([]byte(first))
		if err != nil {
			t.Fatal(err)
		}
		if again := parse(t, shown); again != first {
			t.Errorf("%q\nshown as %q\nfirst %s\nagain %s", md, shown, first, again)
		}
	}
}

// Any plain text at all has to survive being shown and put back.
func FuzzPlainText(f *testing.F) {
	for _, s := range []string{"a", "*a*", "# a", "1. a", "- a", "[x]: y", "&amp;", "~~a~~", "a\n===", "+", "<b>", "|a|", "[ ] a", "\\", "\\*", "_a_", "`", "![a](b)", "a\n- b", "2)", "~~~", "***", "=", "http://a.b", "a  b", "[a][b]", "<!-- x -->", "a|b\n-|-", "<0@0>", "__0__"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var lines []string
		for _, l := range strings.Split(strings.ToValidUTF8(s, ""), "\n") {
			clean := strings.Map(func(r rune) rune {
				if r < ' ' || r == 0x7f || r == 0xfffd {
					return -1
				}
				return r
			}, l)
			if l = strings.Join(strings.Fields(clean), " "); l != "" {
				lines = append(lines, l)
			}
		}
		if len(lines) == 0 {
			return
		}
		var nodes []string
		for _, l := range lines {
			b, _ := json.Marshal(l)
			nodes = append(nodes, `{"type":"text","text":`+string(b)+`}`)
		}
		shown, err := Markdown([]byte(doc(para(strings.Join(nodes, `,{"type":"hardBreak"},`)))))
		if err != nil {
			t.Fatal(err)
		}
		b, err := FromMarkdown(shown)
		if err != nil {
			t.Fatalf("%q: %v", shown, err)
		}
		if err := jiratest.CheckADF(b); err != nil {
			t.Fatalf("%q: %v", shown, err)
		}
		var back node
		_ = json.Unmarshal(b, &back)
		if len(back.Content) != 1 || back.Content[0].Type != "paragraph" {
			t.Fatalf("%q shown as %q came back as %s", lines, shown, b)
		}
		var got strings.Builder
		for _, n := range back.Content[0].Content {
			if n.Type == "hardBreak" {
				got.WriteByte('\n')
			}
			got.WriteString(n.Text)
		}
		if want := strings.Join(lines, "\n"); got.String() != want {
			t.Errorf("%q shown as %q came back as %q", want, shown, got.String())
		}
	})
}

const (
	mention   = `{"type":"paragraph","content":[{"type":"mention","attrs":{"id":"1","text":"@Ada"}},{"type":"text","text":" to check"}]}`
	media     = `{"type":"mediaSingle","attrs":{"layout":"center"},"content":[{"type":"media","attrs":{"type":"file","id":"9","collection":"c","alt":"graph.png"}}]}`
	expand    = `{"type":"expand","attrs":{"title":"Logs"},"content":[{"type":"paragraph","content":[{"type":"text","text":"x"}]}]}`
	colourful = `{"type":"paragraph","content":[{"type":"text","text":"red","marks":[{"type":"textColor","attrs":{"color":"#ff0000"}}]}]}`
)

func TestEditKeepsWhatDidNotChange(t *testing.T) {
	old := doc(para(text("first")) + "," + mention + "," + media + "," + expand + "," + colourful + "," + para(text("last")))
	md, err := Markdown([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	b, lost, err := Edit([]byte(old), strings.Replace(md, "first", "**changed**", 1)+"\n\nadded")
	if err != nil || len(lost) > 0 {
		t.Fatalf("lost %v, err %v", lost, err)
	}
	for _, keep := range []string{mention, media, expand, colourful} {
		if !strings.Contains(string(b), keep) {
			t.Errorf("lost %s in\n%s", keep, b)
		}
	}
	for _, want := range []string{`"changed"`, `"last"`, `"added"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in\n%s", want, b)
		}
	}
	if strings.Contains(string(b), `"first"`) {
		t.Error("the old text is still there")
	}
}

func TestEditSaysWhatItWouldLose(t *testing.T) {
	old := doc(para(text("plain")) + "," + mention + "," + media + "," + expand + "," + colourful)
	_, lost, err := Edit([]byte(old), "all new")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(lost, ", "); got != "a mention, an attachment, an expandable section, coloured text" {
		t.Errorf("got %q", got)
	}
	// Plain blocks can be deleted or changed without a word.
	if _, lost, _ := Edit([]byte(doc(para(text("a"))+`,{"type":"panel","attrs":{"panelType":"info"},"content":[`+para(text("b"))+`]}`)), "new"); len(lost) > 0 {
		t.Errorf("lost %v", lost)
	}
	if _, lost, err := Edit([]byte("null"), "new"); err != nil || len(lost) > 0 {
		t.Errorf("no description before: %v %v", lost, err)
	}
}

func TestEditCanMoveBlocks(t *testing.T) {
	old := doc(para(text("a")) + "," + mention)
	b, lost, err := Edit([]byte(old), "@Ada to check\n\na")
	if err != nil || len(lost) > 0 || !strings.Contains(string(b), mention) {
		t.Errorf("%v %v %s", lost, err, b)
	}
}
