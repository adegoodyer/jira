package cli

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adegoodyer/jira/internal/adf"
	"github.com/adegoodyer/jira/internal/jira"
)

// shortNames stand for fields whose real name differs between projects. Yours, from
// config, come first.
var shortNames = map[string]string{"points": "Story Points, Story point estimate"}

// fieldSet turns names and text into the values Jira wants, checking them against the
// fields an issue really has.
type fieldSet struct {
	app    *App
	client *jira.Client
	fields []jira.Field
	short  map[string]string
	// of says what the fields belong to, for messages.
	of string
	// key is the issue, or the project for a new one.
	key string
	out map[string]any
}

func (s *session) fieldSet(c *jira.Client, fields []jira.Field, of, key string) *fieldSet {
	slices.SortFunc(fields, func(a, b jira.Field) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	short := maps.Clone(shortNames)
	for k, v := range s.cfg.Fields {
		short[strings.ToLower(k)] = v
	}
	return &fieldSet{app: s.app, client: c, fields: fields, short: short, of: of, key: key, out: map[string]any{}}
}

// find looks a field up by name, short name or ID.
func (s *fieldSet) find(name string) (jira.Field, error) {
	names := []string{name}
	if v, ok := s.short[strings.ToLower(name)]; ok {
		names = strings.Split(v, ",")
	}
	var found []jira.Field
	for _, f := range s.fields {
		if f.ID == name || slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(strings.TrimSpace(n), f.Name) }) {
			found = append(found, f)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		var have []string
		for _, f := range s.fields {
			if f.ID != "project" && f.ID != "issuetype" && canSet(f) {
				have = append(have, f.Name)
			}
		}
		if v, ok := s.short[strings.ToLower(name)]; ok {
			name += "\" (" + v + ")"
		} else {
			name += "\""
		}
		return jira.Field{}, errorf("there's no field \"%s on %s; it has: %s", name, s.of, strings.Join(have, ", "))
	}
	ids := make([]string, len(found))
	for i, f := range found {
		ids[i] = f.ID
	}
	return jira.Field{}, errorf("%s has several fields called %q; use an ID: %s", s.of, name, strings.Join(ids, ", "))
}

// setSystem sets one of Jira's own fields, from a flag of its own.
func (s *fieldSet) setSystem(ctx context.Context, id, name string, values ...string) error {
	for _, f := range s.fields {
		if f.ID == id {
			return s.set(ctx, f, values)
		}
	}
	return errorf("%s doesn't have the field %s, or it can't be set there", s.of, name)
}

// setAll sets the fields given as name=value. Repeating one gives a list several values.
func (s *fieldSet) setAll(ctx context.Context, pairs []string) error {
	var order []jira.Field
	values := map[string][]string{}
	for _, p := range pairs {
		name, v, ok := strings.Cut(p, "=")
		if !ok {
			return usagef("--field %q has to be name=value", p)
		}
		f, err := s.find(strings.TrimSpace(name))
		if err != nil {
			return err
		}
		if _, again := values[f.ID]; !again {
			order = append(order, f)
		} else if !f.List {
			return usagef("--field gives %s twice, and it holds one value", f.Name)
		}
		values[f.ID] = append(values[f.ID], strings.TrimSpace(v))
	}
	for _, f := range order {
		if err := s.set(ctx, f, values[f.ID]); err != nil {
			return err
		}
	}
	return nil
}

func (s *fieldSet) set(ctx context.Context, f jira.Field, values []string) error {
	if _, twice := s.out[f.ID]; twice {
		return usagef("%s is given twice", f.Name)
	}
	if !canSet(f) {
		return errorf("%s can't be set from the command line", f.Name)
	}
	empty := len(values) == 1 && values[0] == ""
	if f.Custom == "gh-sprint" && !empty { // described as a list, but set as one number
		n, err := strconv.Atoi(values[0])
		if err != nil || len(values) > 1 {
			return errorf("%s has to be one sprint's number", f.Name)
		}
		s.out[f.ID] = n
		return nil
	}
	if f.List {
		list := []any{}
		for _, v := range values {
			if empty {
				break
			}
			one, err := s.value(ctx, f, v)
			if err != nil {
				return err
			}
			list = append(list, one)
		}
		s.out[f.ID] = list
		return nil
	}
	if empty {
		s.out[f.ID] = nil
		return nil
	}
	v, err := s.value(ctx, f, values[0])
	if err != nil {
		return err
	}
	s.out[f.ID] = v
	return nil
}

func canSet(f jira.Field) bool {
	if f.Custom == "gh-sprint" || len(f.Options) > 0 {
		return true
	}
	switch f.Type {
	case "string", "number", "date", "datetime", "user", "group", "issuelink", "team",
		"option", "option-with-child", "priority", "resolution", "version", "component", "securitylevel":
		return true
	}
	return false
}

func isLongText(f jira.Field) bool {
	return f.ID == "description" || f.ID == "environment" || f.Custom == "textarea"
}

func (s *fieldSet) value(ctx context.Context, f jira.Field, v string) (any, error) {
	switch f.Type {
	case "string":
		if isLongText(f) {
			return adf.FromMarkdown(v)
		}
		return v, nil
	case "team":
		return v, nil
	case "number":
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, errorf("%s has to be a number, not %q", f.Name, v)
		}
		return n, nil
	case "date":
		if _, err := time.Parse(time.DateOnly, v); err != nil {
			return nil, errorf("%s has to be a date such as 2026-12-31, not %q", f.Name, v)
		}
		return v, nil
	case "datetime":
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			t, err = time.ParseInLocation("2006-01-02 15:04", v, s.app.Now().Location())
		}
		if err != nil {
			return nil, errorf("%s has to be a date and time such as 2026-12-31 09:00, not %q", f.Name, v)
		}
		return t.Format("2006-01-02T15:04:05.000-0700"), nil
	case "user":
		u, err := s.user(ctx, f, v)
		if err != nil || u.ID == "" {
			return nil, err
		}
		return map[string]string{"accountId": u.ID}, nil
	case "group":
		return map[string]string{"name": v}, nil
	case "issuelink":
		key := strings.ToUpper(v)
		if !keyPattern.MatchString(key) {
			return nil, errorf("%s has to be an issue such as ABC-123, not %q", f.Name, v)
		}
		return map[string]string{"key": key}, nil
	}
	parent, child, _ := strings.Cut(v, "/")
	for _, o := range f.Options {
		if strings.EqualFold(o.Name, v) || o.ID == v {
			return map[string]any{"id": o.ID}, nil
		}
		if f.Type != "option-with-child" || !strings.EqualFold(o.Name, strings.TrimSpace(parent)) {
			continue
		}
		for _, c := range o.Children {
			if strings.EqualFold(c.Name, strings.TrimSpace(child)) {
				return map[string]any{"id": o.ID, "child": map[string]string{"id": c.ID}}, nil
			}
		}
		return nil, errorf("%s has no choice %q under %s; there's %s", f.Name, strings.TrimSpace(child), o.Name, optionNames(o.Children))
	}
	if len(f.Options) == 0 {
		return nil, errorf("%s has nothing to choose from yet", f.Name)
	}
	return nil, errorf("%s has no choice %q; there's %s", f.Name, v, optionNames(f.Options))
}

func optionNames(options []jira.Option) string {
	const most = 20
	var names []string
	for _, o := range options {
		if len(names) == most {
			names = append(names, "and "+strconv.Itoa(len(options)-most)+" more")
			break
		}
		names = append(names, o.Name)
	}
	return strings.Join(names, ", ")
}

func (s *fieldSet) user(ctx context.Context, f jira.Field, who string) (jira.User, error) {
	if f.ID == "assignee" {
		return assignee(ctx, s.client, s.key, who)
	}
	if who == "me" {
		return s.client.Myself(ctx)
	}
	return findUser(ctx, s.client, who)
}

// assignee finds who an issue should go to. Nobody has no ID.
func assignee(ctx context.Context, c *jira.Client, key, who string) (jira.User, error) {
	switch who {
	case "none":
		return jira.User{Name: "nobody"}, nil
	case "me":
		return c.Myself(ctx)
	}
	found, err := c.Assignable(ctx, key, who)
	if err != nil {
		return jira.User{}, err
	}
	u, err := pickUser(found, who, c.Host)
	if len(found) == 0 && err != nil {
		err = errorf("%s can't be assigned to anyone matching %q", key, who)
	}
	return u, err
}

// complete asks for the required fields that haven't been given, or says which they are.
func (s *fieldSet) complete(ctx context.Context, skip ...string) error {
	var missing []string
	for _, f := range s.fields {
		if _, given := s.out[f.ID]; given || !f.Required || f.HasDefault || slices.Contains(skip, f.ID) {
			continue
		}
		if !canSet(f) {
			return errorf("%s needs %s, which can't be set from the command line; use the browser", s.of, f.Name)
		}
		if s.app.Prompt == nil {
			m := "  --field \"" + f.Name + "=...\""
			if len(f.Options) > 0 {
				m += "  one of " + optionNames(f.Options)
			}
			missing = append(missing, m)
			continue
		}
		var answer string
		if len(f.Options) > 0 {
			names := make([]string, len(f.Options))
			for i, o := range f.Options {
				names[i] = o.Name
			}
			i, err := s.app.Prompt.Choose(f.Name, names)
			if err != nil {
				return err
			}
			answer = f.Options[i].ID // two choices can have the same name
		} else {
			var err error
			if answer, err = s.app.Prompt.Ask(f.Name); err != nil {
				return err
			}
		}
		if answer == "" {
			return usagef("%s is needed", f.Name)
		}
		if err := s.set(ctx, f, []string{answer}); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		return usagef("%s also needs:\n%s", s.of, strings.Join(missing, "\n"))
	}
	return nil
}

// named puts field names in place of IDs in an error from Jira.
func (s *fieldSet) named(err error) error {
	e, ok := errors.AsType[*jira.Error](err)
	if !ok || len(e.Fields) == 0 {
		return err
	}
	out := *e
	out.Fields = map[string]string{}
	for id, msg := range e.Fields {
		for _, f := range s.fields {
			if f.ID == id {
				id = f.Name
				break
			}
		}
		out.Fields[id] = msg
	}
	return &out
}
