package jira

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Project is what --json prints, so its field names have to stay the same between releases.
type Project struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Site string `json:"site"`
	URL  string `json:"url"`
	// Managed is team or company: who sets up its workflows and fields.
	Managed string `json:"managed"`
	// Type is software, business or service_desk.
	Type        string     `json:"type"`
	Lead        *User      `json:"lead"`
	Description string     `json:"description"`
	Issues      int        `json:"issues"`
	LastUpdate  *time.Time `json:"lastUpdate"`
}

// ProjectDetail is a project with what's set up in it.
type ProjectDetail struct {
	Project
	IssueTypes []IssueType `json:"issueTypes"`
	Components []Component `json:"components"`
	Versions   []Version   `json:"versions"`
}

type Component struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Lead        *User  `json:"lead"`
	// Issues is how many issues it's on, where Jira says.
	Issues int `json:"issues"`
}

type Version struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Released    bool    `json:"released"`
	Archived    bool    `json:"archived"`
	StartDate   *string `json:"startDate"`
	ReleaseDate *string `json:"releaseDate"`
	Overdue     bool    `json:"overdue"`
	// Progress is how far along its issues are, where Jira says.
	Progress *Progress `json:"progress,omitempty"`
}

type apiProject struct {
	Key, Name, Style, ProjectTypeKey, Description string
	Lead                                          *apiUser
	Insight                                       *struct {
		TotalIssueCount     int
		LastIssueUpdateTime apiTime
	}
}

func (c *Client) project(in apiProject) Project {
	out := Project{Key: in.Key, Name: in.Name, Site: c.Host, URL: c.BrowseURL(in.Key), Managed: managed(in.Style),
		Type: in.ProjectTypeKey, Description: strings.TrimSpace(in.Description)}
	if in.Lead != nil {
		u := in.Lead.user()
		out.Lead = &u
	}
	if in.Insight != nil {
		out.Issues = in.Insight.TotalIssueCount
		if t := in.Insight.LastIssueUpdateTime.Time; !t.IsZero() {
			out.LastUpdate = &t
		}
	}
	return out
}

// managed is what people call a project's style: next-gen is team-managed, and
// classic company-managed.
func managed(style string) string {
	switch style {
	case "next-gen":
		return "team"
	case "classic":
		return "company"
	}
	return style
}

// Projects returns the projects you can see, by key; only key when it isn't "".
func (c *Client) Projects(ctx context.Context, key string) ([]Project, error) {
	out := []Project{}
	q := url.Values{"expand": {"lead,description,insight"}, "orderBy": {"key"}, "maxResults": {"100"}}
	if key != "" {
		q.Set("keys", key)
	}
	for {
		var page struct {
			IsLast bool
			Values []apiProject
		}
		q.Set("startAt", strconv.Itoa(len(out)))
		if err := c.get(ctx, "read:jira-work", "project/search", q, &page); err != nil {
			return nil, err
		}
		for _, p := range page.Values {
			out = append(out, c.project(p))
		}
		if page.IsLast || len(page.Values) == 0 {
			return out, nil
		}
	}
}

// ErrNoProject means there's no project with a key, or you can't see it.
type ErrNoProject struct{ Key, Host string }

func (e ErrNoProject) Error() string {
	return "there's no project " + e.Key + " on " + e.Host + ", or you aren't allowed to see it"
}

// Project returns one project, with its issue types, components and versions.
func (c *Client) Project(ctx context.Context, key string) (*ProjectDetail, error) {
	found, err := c.Projects(ctx, key)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, ErrNoProject{key, c.Host}
	}
	var in struct {
		IssueTypes []IssueType
		Components []struct {
			ID, Name, Description string
			Lead                  *apiUser
		}
		Versions []Version
	}
	if err := c.get(ctx, "read:jira-work", "project/"+url.PathEscape(key), url.Values{"expand": {"issueTypes"}}, &in); err != nil {
		return nil, err
	}
	d := &ProjectDetail{Project: found[0], IssueTypes: append([]IssueType{}, in.IssueTypes...), Components: []Component{},
		Versions: append([]Version{}, in.Versions...)}
	// Epics, then standard types, then sub-tasks: the order they nest in.
	slices.SortStableFunc(d.IssueTypes, func(a, b IssueType) int { return b.Level - a.Level })
	for _, in := range in.Components {
		comp := Component{ID: in.ID, Name: in.Name, Description: in.Description}
		if in.Lead != nil {
			u := in.Lead.user()
			comp.Lead = &u
		}
		d.Components = append(d.Components, comp)
	}
	return d, nil
}
