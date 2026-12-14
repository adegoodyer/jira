package jiratest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// CheckADF reports the first thing in a document that Jira would refuse. It covers
// what this program can write, from Atlassian's published schema.
func CheckADF(doc []byte) error {
	var root map[string]any
	if err := json.Unmarshal(doc, &root); err != nil {
		return err
	}
	if root["type"] != "doc" || root["version"] != float64(1) {
		return fmt.Errorf("not a version 1 doc: %s", doc)
	}
	return checkNode(root, "")
}

const anyBlock = "paragraph heading rule codeBlock blockquote panel bulletList orderedList taskList table "
const inlines = "text hardBreak mention emoji status date inlineCard"

var children = map[string]string{
	"doc":         anyBlock + "mediaSingle expand decisionList layoutSection extension blockCard",
	"paragraph":   inlines,
	"heading":     inlines,
	"codeBlock":   "text",
	"blockquote":  "paragraph bulletList orderedList codeBlock",
	"panel":       "paragraph heading bulletList orderedList codeBlock taskList rule",
	"bulletList":  "listItem",
	"orderedList": "listItem",
	"listItem":    "paragraph bulletList orderedList codeBlock taskList",
	"taskList":    "taskItem taskList",
	"taskItem":    inlines,
	"table":       "tableRow",
	"tableRow":    "tableHeader tableCell",
	"tableHeader": "paragraph bulletList orderedList codeBlock blockquote panel heading rule taskList",
	"tableCell":   "paragraph bulletList orderedList codeBlock blockquote panel heading rule taskList",
	"expand":      anyBlock,
}

func checkNode(n map[string]any, parent string) error {
	kind, _ := n["type"].(string)
	if parent != "" {
		if allowed, known := children[parent]; known && !slices.Contains(strings.Fields(allowed), kind) {
			return fmt.Errorf("%s can't hold %s", parent, kind)
		}
	}
	attrs, _ := n["attrs"].(map[string]any)
	content, _ := n["content"].([]any)
	marks := map[string]bool{}
	list, _ := n["marks"].([]any)
	for _, m := range list {
		t, _ := m.(map[string]any)["type"].(string)
		if marks[t] {
			return fmt.Errorf("mark %s twice", t)
		}
		marks[t] = true
	}
	switch kind {
	case "text":
		if s, _ := n["text"].(string); s == "" {
			return fmt.Errorf("empty text in %s", parent)
		}
		if marks["code"] && (marks["strong"] || marks["em"] || marks["strike"]) {
			return fmt.Errorf("code can only be combined with a link")
		}
		if parent == "codeBlock" && len(marks) > 0 {
			return fmt.Errorf("marks in a code block")
		}
	case "taskList", "taskItem":
		if id, _ := attrs["localId"].(string); id == "" {
			return fmt.Errorf("%s without a localId", kind)
		}
	case "blockquote", "panel", "bulletList", "orderedList", "listItem", "table", "tableRow", "tableCell", "tableHeader":
		if len(content) == 0 {
			return fmt.Errorf("empty %s", kind)
		}
	case "heading":
		if l, _ := attrs["level"].(float64); l < 1 || l > 6 {
			return fmt.Errorf("heading level %v", attrs["level"])
		}
	}
	for i, c := range content {
		child, ok := c.(map[string]any)
		if !ok {
			return fmt.Errorf("%s holds %v", kind, c)
		}
		if kind == "listItem" && i == 0 && child["type"] != "paragraph" && child["type"] != "codeBlock" {
			return fmt.Errorf("listItem starts with %v", child["type"])
		}
		if err := checkNode(child, kind); err != nil {
			return err
		}
	}
	return nil
}
