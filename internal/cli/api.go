package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

type apiOptions struct {
	method          string
	text, typed     []string
	input           string
	paginate        bool
	json            jsonFlags
	methodSet, data bool
}

func (a *App) apiCmd() *cobra.Command {
	var o apiOptions
	cmd := &cobra.Command{
		Use:   "api <path>",
		Short: "Make any request to Jira's REST API",
		Long: `Make any request to Jira's REST API, and print Jira's answer as it was sent,
ending in a line break.

<path> is under /rest/api/3/, as in issue/ABC-123, or starts with /rest/ for another
API, as in /rest/agile/1.0/board. It can have a query, and be a whole address on a
site you're logged in to.

{issue} in it is the issue the current git branch names, and {project} the current project.

-f sets a field as text, and -F as a number, true, false or null, or a file's text
with @file. A dotted name such as fields.summary makes nested JSON. For GET they go in
the query. Fields, or --input, make it a POST, unless -X says otherwise or there's
--paginate.

An answer that isn't a success is printed too, and the exit code is 1, or 4 for a
token that's missing a scope. For a path that doesn't exist, Jira says the same as
for a missing scope, so check the path first.

References: https://developer.atlassian.com/cloud/jira/platform/rest/v3/ and
https://developer.atlassian.com/cloud/jira/software/rest/ for boards and sprints.`,
		Example: `  jira api myself
  jira api issue/{issue} --jq .fields.status.name
  jira api search/jql -f jql="project = ABC" -f fields=summary --paginate --jq ".[].key"
  jira api /rest/agile/1.0/board --paginate
  jira api -X PUT issue/ABC-123 -f fields.summary="New summary"
  jira api issue/ABC-123/comment --input comment.json`,
		Args: args(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.methodSet = cmd.Flags().Changed("method")
			if err := o.json.check(); err != nil {
				return err
			}
			return a.api(cmd.Context(), args[0], &o)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&o.method, "method", "X", "GET", "GET, POST, PUT, PATCH or DELETE")
	f.StringArrayVarP(&o.text, "field", "f", nil, "a field as text, as `name=value`; repeat for more")
	f.StringArrayVarP(&o.typed, "typed-field", "F", nil, "a field as a number, true, false, null or @file, as `name=value`")
	f.StringVar(&o.input, "input", "", "send this `file` as the body, or - for standard input")
	f.BoolVar(&o.paginate, "paginate", false, "follow every page, and print their items as one list")
	o.json.add(cmd)
	return cmd
}

func (a *App) api(ctx context.Context, path string, o *apiOptions) error {
	o.data = len(o.text)+len(o.typed) > 0
	method := strings.ToUpper(o.method)
	if !o.methodSet && !o.paginate && (o.data || o.input != "") {
		method = http.MethodPost
	}
	if !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, method) {
		return usagef("-X %s isn't a method this can use; there's GET, POST, PUT, PATCH and DELETE", o.method)
	}
	if o.input != "" && o.data {
		return usagef("use --input or fields, not both")
	}
	if o.paginate && method != http.MethodGet {
		return usagef("--paginate only works with GET")
	}
	fields, err := a.apiFields(o)
	if err != nil {
		return err
	}
	s, err := a.session(ctx)
	if err != nil {
		return explain(err)
	}
	c, path, err := s.apiTarget(ctx, path)
	if err != nil {
		return explain(err)
	}
	var body []byte
	switch {
	case o.input != "":
		text, err := a.readText(o.input)
		if err != nil {
			return err
		}
		body = []byte(text)
	case o.data && (method == http.MethodGet || method == http.MethodDelete):
		path = withQuery(path, func(q url.Values) {
			for k, v := range flatten(fields, "") {
				q.Set(k, v)
			}
		})
	case o.data:
		if body, err = json.Marshal(fields); err != nil {
			return err
		}
	}
	if o.paginate {
		return a.apiPages(ctx, c, path, o)
	}
	_, answer, err := c.Raw(ctx, method, path, body)
	if perr := a.printAnswer(ctx, answer, &o.json); err == nil {
		err = perr
	}
	return answered(err)
}

// answered adds the status to an error from Jira, as a script may need it.
func answered(err error) error {
	e, ok := errors.AsType[*jira.Error](err)
	if !ok || e.Status == http.StatusUnauthorized {
		return explain(err)
	}
	return errorf("%s answered %d %s: %v", e.Host, e.Status, http.StatusText(e.Status), e)
}

// apiTarget picks the site and turns the path into one from the site's root.
func (s *session) apiTarget(ctx context.Context, path string) (*jira.Client, string, error) {
	if strings.Contains(path, "{issue}") {
		key, err := s.branchIssue(ctx)
		if err != nil {
			return nil, "", err
		}
		path = strings.ReplaceAll(path, "{issue}", key)
	}
	if strings.Contains(path, "{project}") {
		p := s.project(ctx)
		if p == "" {
			return nil, "", usagef("{project} needs a current project: use --project, or set one with jira config set project")
		}
		path = strings.ReplaceAll(path, "{project}", url.PathEscape(p))
	}
	if !strings.Contains(path, "://") {
		if !strings.HasPrefix(path, "/") {
			path = "/rest/api/3/" + path
		}
		c, err := s.forProject(ctx, "")
		return c, path, err
	}
	u, err := url.Parse(path)
	if err != nil {
		return nil, "", usagef("%q isn't an address", path)
	}
	path = u.EscapedPath()
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	if s.env != nil {
		if !strings.EqualFold(u.Host, s.env.Host) {
			return nil, "", usagef("%s isn't on JIRA_SITE, which is %s", u.Host, s.env.Host)
		}
		return s.env, path, nil
	}
	site, err := s.named(u.Host)
	if err != nil {
		return nil, "", err
	}
	c, err := s.client(site)
	return c, path, err
}

// apiFields builds the fields into nested JSON.
func (a *App) apiFields(o *apiOptions) (map[string]any, error) {
	out := map[string]any{}
	set := func(pair string, typed bool) error {
		name, raw, ok := strings.Cut(pair, "=")
		if !ok || name == "" {
			return usagef("a field has to be name=value, not %q", pair)
		}
		var v any = raw
		if typed {
			switch {
			case raw == "true", raw == "false", raw == "null":
				_ = json.Unmarshal([]byte(raw), &v)
			case strings.HasPrefix(raw, "@"):
				text, err := a.readText(strings.TrimPrefix(raw, "@"))
				if err != nil {
					return err
				}
				v = text
			default:
				if _, err := strconv.ParseFloat(raw, 64); err == nil {
					v = json.Number(raw)
				}
			}
		}
		parts := strings.Split(name, ".")
		m := out
		for _, p := range parts[:len(parts)-1] {
			next, ok := m[p].(map[string]any)
			if _, taken := m[p]; taken && !ok {
				return usagef("%s is a field and holds others as well", p)
			}
			if !ok {
				next = map[string]any{}
				m[p] = next
			}
			m = next
		}
		last := parts[len(parts)-1]
		if _, taken := m[last]; taken {
			return usagef("%s is given twice", name)
		}
		m[last] = v
		return nil
	}
	for _, p := range o.text {
		if err := set(p, false); err != nil {
			return nil, err
		}
	}
	for _, p := range o.typed {
		if err := set(p, true); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// flatten turns nested fields back into query names, such as fields.summary.
func flatten(m map[string]any, prefix string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		switch v := v.(type) {
		case map[string]any:
			for fk, fv := range flatten(v, prefix+k+".") {
				out[fk] = fv
			}
		case nil:
			out[prefix+k] = "null"
		case json.Number:
			out[prefix+k] = v.String()
		case bool:
			out[prefix+k] = strconv.FormatBool(v)
		default:
			out[prefix+k], _ = v.(string)
		}
	}
	return out
}

func withQuery(path string, edit func(url.Values)) string {
	base, query, _ := strings.Cut(path, "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		q = url.Values{}
	}
	edit(q)
	if len(q) == 0 {
		return base
	}
	return base + "?" + q.Encode()
}

// printAnswer prints Jira's answer: as it is when piped, indented in a terminal.
func (a *App) printAnswer(ctx context.Context, answer []byte, j *jsonFlags) error {
	if len(bytes.TrimSpace(answer)) == 0 {
		return nil
	}
	// As it was sent, but ending a line, so nothing printed after it joins on.
	asSent := func() error {
		if !bytes.HasSuffix(answer, []byte("\n")) {
			answer = append(answer, '\n')
		}
		_, err := a.Out.Write(answer)
		return err
	}
	if !json.Valid(answer) {
		if a.OutTTY {
			a.printf("%s\n", term.Clean(strings.TrimRight(string(answer), "\n")))
			return nil
		}
		return asSent()
	}
	if j.on() {
		var v any
		if err := json.Unmarshal(answer, &v); err != nil {
			return err
		}
		return a.printJSON(ctx, j, v)
	}
	if !a.OutTTY {
		return asSent()
	}
	var b bytes.Buffer
	if err := json.Indent(&b, answer, "", "  "); err != nil {
		return err
	}
	a.printf("%s\n", term.Clean(b.String()))
	return nil
}

// listKeys are where Jira puts the items of a page, most likely first.
var listKeys = []string{"values", "issues", "comments", "worklogs", "results", "users", "sprints", "boards"}

// apiPages follows every page of an answer, in whichever way Jira pages it.
func (a *App) apiPages(ctx context.Context, c *jira.Client, path string, o *apiOptions) error {
	items := []any{}
	for range 10000 {
		_, answer, err := c.Raw(ctx, http.MethodGet, path, nil)
		if err != nil {
			_ = a.printAnswer(ctx, answer, &jsonFlags{})
			return answered(err)
		}
		var page any
		if err := json.Unmarshal(answer, &page); err != nil {
			return errorf("unexpected answer from %s: %w", c.Host, err)
		}
		m, ok := page.(map[string]any)
		if !ok { // a plain list has no pages
			if list, ok := page.([]any); ok {
				items = append(items, list...)
				break
			}
			return a.printAnswer(ctx, answer, &o.json)
		}
		key := ""
		for _, k := range listKeys {
			if _, ok := m[k].([]any); ok {
				key = k
				break
			}
		}
		if key == "" {
			return errorf("there's no list in this answer to follow the pages of; leave out --paginate")
		}
		list := m[key].([]any)
		items = append(items, list...)
		token, _ := m["nextPageToken"].(string)
		start, hasStart := m["startAt"].(float64)
		total, hasTotal := m["total"].(float64)
		last, _ := m["isLast"].(bool)
		switch {
		case token != "":
			path = withQuery(path, func(q url.Values) { q.Set("nextPageToken", token) })
			continue
		case last || len(list) == 0 || !hasStart && !hasTotal:
		case hasTotal && int(start)+len(list) >= int(total):
		default:
			next := strconv.Itoa(int(start) + len(list))
			path = withQuery(path, func(q url.Values) { q.Set("startAt", next) })
			continue
		}
		break
	}
	b, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return a.printAnswer(ctx, b, &o.json)
}
