package jira

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Scopes for Jira Software's API. Its endpoints have no classic scopes, only these.
const (
	scopeBoards      = "read:board-scope:jira-software read:project:jira"
	scopeBoard       = "read:board-scope:jira-software read:issue-details:jira"
	scopeSprints     = "read:sprint:jira-software"
	scopeSprintWrite = "write:sprint:jira-software"
	scopeBacklog     = "write:board-scope:jira-software"
)

// Board is what --json prints, so its field names have to stay the same between releases.
type Board struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Type is scrum, kanban, or simple for a team-managed project's board.
	Type    string `json:"type"`
	Project string `json:"project"`
	Site    string `json:"site"`
	URL     string `json:"url"`
}

// Sprint is what --json prints, so its field names have to stay the same between releases.
type Sprint struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// State is future, active or closed.
	State     string     `json:"state"`
	Goal      string     `json:"goal"`
	Start     *time.Time `json:"start"`
	End       *time.Time `json:"end"`
	Completed *time.Time `json:"completed"`
	// Board is the one the sprint was made on.
	Board int    `json:"board"`
	Site  string `json:"site"`
}

// SprintDetail is a sprint with its issues.
type SprintDetail struct {
	Sprint
	Issues []Issue `json:"issues"`
}

type apiBoard struct {
	ID       int
	Name     string
	Type     string
	Location struct{ ProjectKey string }
}

func (c *Client) board(in apiBoard) Board {
	return Board{ID: in.ID, Name: in.Name, Type: in.Type, Project: in.Location.ProjectKey, Site: c.Host, URL: c.BoardURL(in.ID)}
}

// BoardURL is a board's address. The old one is used because the new one differs
// between team-managed and company-managed projects, and Jira redirects it.
func (c *Client) BoardURL(id int) string {
	return "https://" + c.Host + "/secure/RapidBoard.jspa?rapidView=" + strconv.Itoa(id)
}

// Boards returns the boards for a project, or on the site when it's "", whose names
// have name in them, or all of them when it's "".
func (c *Client) Boards(ctx context.Context, project, name string) ([]Board, error) {
	q := url.Values{}
	if project != "" {
		q.Set("projectKeyOrId", project)
	}
	if name != "" {
		q.Set("name", name)
	}
	out := []Board{}
	err := agilePages(ctx, c, scopeBoards, "board", q, func(b apiBoard) { out = append(out, c.board(b)) })
	return out, err
}

func (c *Client) Board(ctx context.Context, id int) (Board, error) {
	var in apiBoard
	err := c.get(ctx, scopeBoard, agile+"board/"+strconv.Itoa(id), nil, &in)
	return c.board(in), err
}

type apiSprint struct {
	ID                               int
	Name, State, Goal                string
	StartDate, EndDate, CompleteDate *time.Time
	OriginBoardID                    int
}

func (c *Client) sprint(in apiSprint) Sprint {
	utc := func(t *time.Time) *time.Time {
		if t == nil {
			return nil
		}
		u := t.UTC()
		return &u
	}
	return Sprint{ID: in.ID, Name: in.Name, State: in.State, Goal: strings.TrimSpace(in.Goal),
		Start: utc(in.StartDate), End: utc(in.EndDate), Completed: utc(in.CompleteDate), Board: in.OriginBoardID, Site: c.Host}
}

// Sprints returns a board's sprints in these states, or in any when there are none,
// in the board's order: closed, then active, then future in the order they'll run.
func (c *Client) Sprints(ctx context.Context, board int, states ...string) ([]Sprint, error) {
	q := url.Values{}
	if len(states) > 0 {
		q.Set("state", strings.Join(states, ","))
	}
	out := []Sprint{}
	err := agilePages(ctx, c, scopeSprints, "board/"+strconv.Itoa(board)+"/sprint", q, func(s apiSprint) { out = append(out, c.sprint(s)) })
	return out, err
}

func (c *Client) Sprint(ctx context.Context, id int) (Sprint, error) {
	var in apiSprint
	err := c.get(ctx, scopeSprints, agile+"sprint/"+strconv.Itoa(id), nil, &in)
	return c.sprint(in), err
}

// moveLimit is the most issues Jira moves in one request.
const moveLimit = 50

// MoveToSprint puts issues in a sprint that isn't closed, taking them out of any other.
func (c *Client) MoveToSprint(ctx context.Context, sprint int, keys []string) error {
	return c.move(ctx, scopeSprintWrite, agile+"sprint/"+strconv.Itoa(sprint)+"/issue", keys)
}

// MoveToBacklog takes issues out of their sprints.
func (c *Client) MoveToBacklog(ctx context.Context, keys []string) error {
	return c.move(ctx, scopeBacklog, agile+"backlog/issue", keys)
}

func (c *Client) move(ctx context.Context, scope, path string, keys []string) error {
	for len(keys) > 0 {
		n := min(len(keys), moveLimit)
		r := request{method: http.MethodPost, scope: scope, path: path, body: map[string][]string{"issues": keys[:n]}, changes: true}
		if err := c.send(ctx, r); err != nil {
			return err
		}
		keys = keys[n:]
	}
	return nil
}

// agilePages reads every page of a list from Jira Software's API, which pages with
// startAt and isLast.
func agilePages[T any](ctx context.Context, c *Client, scope, path string, q url.Values, each func(T)) error {
	q.Set("maxResults", "50")
	for start := 0; ; {
		q.Set("startAt", strconv.Itoa(start))
		var page struct {
			IsLast bool
			Values []T
		}
		if err := c.get(ctx, scope, agile+path, q, &page); err != nil {
			return err
		}
		for _, v := range page.Values {
			each(v)
		}
		start += len(page.Values)
		if page.IsLast || len(page.Values) == 0 {
			return nil
		}
	}
}

// SprintChange is what to change about a sprint. nil leaves something as it is, and
// an empty Goal clears it.
type SprintChange struct {
	Name, Goal *string
	Start, End *time.Time
	// State is active to start the sprint, or closed to close it.
	State string
}

func (ch SprintChange) body() map[string]any {
	out := map[string]any{}
	if ch.Name != nil {
		out["name"] = *ch.Name
	}
	if ch.Goal != nil {
		out["goal"] = *ch.Goal
	}
	if ch.Start != nil {
		out["startDate"] = apiDate(*ch.Start)
	}
	if ch.End != nil {
		out["endDate"] = apiDate(*ch.End)
	}
	if ch.State != "" {
		out["state"] = ch.State
	}
	return out
}

func apiDate(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// CreateSprint makes a future sprint on a board.
func (c *Client) CreateSprint(ctx context.Context, board int, ch SprintChange) (Sprint, error) {
	body := ch.body()
	body["originBoardId"] = board
	var out apiSprint
	err := c.send(ctx, request{method: http.MethodPost, scope: scopeSprintWrite, path: agile + "sprint", body: body, out: &out, changes: true})
	return c.sprint(out), err
}

// UpdateSprint changes only what ch has. A closed sprint's name and goal are all that
// can change, and only a future sprint can start, and only an active one close.
func (c *Client) UpdateSprint(ctx context.Context, id int, ch SprintChange) (Sprint, error) {
	var out apiSprint
	err := c.send(ctx, request{method: http.MethodPost, scope: scopeSprintWrite, path: agile + "sprint/" + strconv.Itoa(id), body: ch.body(), out: &out, changes: true})
	return c.sprint(out), err
}
