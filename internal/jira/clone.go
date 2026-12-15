package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

// Original is an issue as it's read for cloning.
type Original struct {
	Key, Summary string
	Subtasks     []string
	project      string
	typeID       string
	fields       map[string]json.RawMessage
}

// ReadOriginal reads everything about an issue that a clone could copy.
func (c *Client) ReadOriginal(ctx context.Context, key string) (*Original, error) {
	var in struct{ Fields map[string]json.RawMessage }
	if err := c.get(ctx, "read:jira-work", "issue/"+url.PathEscape(key), url.Values{"fields": {"*all"}}, &in); err != nil {
		return nil, err
	}
	var f struct {
		Summary   string
		Project   struct{ Key string }
		IssueType struct{ ID string }
		Subtasks  []struct{ Key string }
	}
	b, _ := json.Marshal(in.Fields)
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("unexpected answer from %s about %s: %w", c.Host, key, err)
	}
	o := &Original{Key: key, Summary: f.Summary, project: f.Project.Key, typeID: f.IssueType.ID, fields: in.Fields}
	for _, s := range f.Subtasks {
		o.Subtasks = append(o.Subtasks, s.Key)
	}
	return o, nil
}

// notCloned are fields a new issue can have that aren't copied, without a word:
// who reported it is whoever clones it, and the rest belong to the original or say
// nothing a person would miss.
var notCloned = map[string]bool{"project": true, "issuetype": true, "summary": true, "reporter": true, "parent": true,
	"timetracking": true, "issuerestriction": true, "attachment": true, "issuelinks": true}

var notClonedCustom = map[string]bool{"gh-sprint": true, "gh-lexo-rank": true, "devsummarycf": true, "atlas-project": true}

// Clone makes a copy of an issue in its project, with summary, under parent when
// that isn't "" and otherwise under the original's, and returns the new key. Each
// field a new issue of its type can have is copied, in the form Jira takes for a new
// issue. skipped names those that had a value but couldn't be.
func (c *Client) Clone(ctx context.Context, o *Original, summary, parent string) (key string, skipped []string, err error) {
	allowed, err := c.CreateFields(ctx, o.project, o.typeID)
	if err != nil {
		return "", nil, err
	}
	fields := map[string]any{"project": map[string]string{"key": o.project}, "issuetype": map[string]string{"id": o.typeID}, "summary": summary}
	for _, f := range allowed {
		raw, ok := o.fields[f.ID]
		if !ok || notCloned[f.ID] || notClonedCustom[f.Custom] || empty(raw) {
			continue
		}
		if v, ok := input(f, raw); ok {
			fields[f.ID] = v
		} else {
			skipped = append(skipped, f.Name)
		}
	}
	if t := estimate(o.fields["timetracking"]); t != nil && hasField(allowed, "timetracking") {
		fields["timetracking"] = t
	}
	switch {
	case parent != "":
		fields["parent"] = map[string]string{"key": parent}
	case !empty(o.fields["parent"]) && hasField(allowed, "parent"):
		var p struct{ Key string }
		_ = json.Unmarshal(o.fields["parent"], &p)
		fields["parent"] = map[string]string{"key": p.Key}
	}
	key, err = c.Create(ctx, fields)
	return key, skipped, err
}

// input turns a field's value, as Jira gives it, into what Jira takes for a new
// issue. Jira doesn't take back everything it gives, so only the kinds of value it's
// known to take are copied.
func input(f Field, raw json.RawMessage) (any, bool) {
	if f.List {
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) != nil {
			return nil, false
		}
		out := []any{}
		for _, v := range list {
			one, ok := input(Field{Type: f.Type}, v)
			if !ok {
				return nil, false
			}
			out = append(out, one)
		}
		return out, true
	}
	var v struct {
		ID, AccountID, GroupID, Name string
		Child                        *struct{ ID string }
	}
	switch f.Type {
	case "string", "number", "date", "datetime":
		return raw, true // text, or a document for rich text
	case "user":
		if json.Unmarshal(raw, &v) != nil || v.AccountID == "" {
			return nil, false
		}
		return map[string]string{"accountId": v.AccountID}, true
	case "group":
		if json.Unmarshal(raw, &v) != nil || v.GroupID == "" && v.Name == "" {
			return nil, false
		}
		if v.GroupID != "" {
			return map[string]string{"groupId": v.GroupID}, true
		}
		return map[string]string{"name": v.Name}, true
	case "option", "priority", "version", "component", "securitylevel":
		if json.Unmarshal(raw, &v) != nil || v.ID == "" {
			return nil, false
		}
		return map[string]string{"id": v.ID}, true
	case "option-with-child":
		if json.Unmarshal(raw, &v) != nil || v.ID == "" {
			return nil, false
		}
		out := map[string]any{"id": v.ID}
		if v.Child != nil {
			out["child"] = map[string]string{"id": v.Child.ID}
		}
		return out, true
	}
	return nil, false
}

func hasField(fields []Field, id string) bool {
	for _, f := range fields {
		if f.ID == id {
			return true
		}
	}
	return false
}

func empty(v json.RawMessage) bool {
	v = bytes.TrimSpace(v)
	return len(v) == 0 || bytes.Equal(v, []byte("null")) || bytes.Equal(v, []byte("[]")) || bytes.Equal(v, []byte(`""`))
}

// estimate is the original's estimate for a clone, with nothing yet spent against it.
func estimate(raw json.RawMessage) map[string]string {
	var t struct{ OriginalEstimate string }
	if empty(raw) || json.Unmarshal(raw, &t) != nil || t.OriginalEstimate == "" {
		return nil
	}
	return map[string]string{"originalEstimate": t.OriginalEstimate, "remainingEstimate": t.OriginalEstimate}
}
