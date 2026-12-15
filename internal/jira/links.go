package jira

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// LinkType is a kind of link, such as Blocks, which reads "blocks" one way and "is
// blocked by" the other.
type LinkType struct {
	ID, Name, Inward, Outward string
}

func (c *Client) LinkTypes(ctx context.Context) ([]LinkType, error) {
	var out struct{ IssueLinkTypes []LinkType }
	err := c.get(ctx, "read:jira-work", "issueLinkType", nil, &out)
	return out.IssueLinkTypes, err
}

// Link links two issues so that from reads relation to: with Blocks, "from blocks to".
// Jira's names for the two ends read the other way round.
func (c *Client) Link(ctx context.Context, kind LinkType, from, to string) error {
	body := map[string]any{"type": map[string]string{"name": kind.Name},
		"inwardIssue": map[string]string{"key": from}, "outwardIssue": map[string]string{"key": to}}
	return c.change(ctx, http.MethodPost, "issueLink", body, nil)
}

// Links returns an issue's links to other issues.
func (c *Client) Links(ctx context.Context, key string) ([]IssueLink, error) {
	var in struct {
		Fields struct{ IssueLinks []apiLink }
	}
	if err := c.get(ctx, "read:jira-work", "issue/"+url.PathEscape(key), url.Values{"fields": {"issuelinks"}}, &in); err != nil {
		return nil, err
	}
	out := []IssueLink{}
	for _, l := range in.Fields.IssueLinks {
		out = append(out, l.link())
	}
	return out, nil
}

func (c *Client) Unlink(ctx context.Context, id string) error {
	return c.change(ctx, http.MethodDelete, "issueLink/"+url.PathEscape(id), nil, nil)
}

// IssueLink is a link as seen from one issue. Its field names are what --json
// prints, so they have to stay the same between releases.
type IssueLink struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// Relation is how the issue relates to the other, such as "blocks".
	Relation       string `json:"relation"`
	Key            string `json:"key"`
	Summary        string `json:"summary"`
	Status         string `json:"status"`
	StatusCategory string `json:"statusCategory"`
}

type apiLink struct {
	ID   string
	Type struct{ Name, Inward, Outward string }
	// Jira names the other end: outwardIssue when this one is first, as in "this
	// blocks that".
	InwardIssue, OutwardIssue *struct {
		Key    string
		Fields struct {
			Summary string
			Status  struct {
				Name           string
				StatusCategory struct{ Key string }
			}
		}
	}
}

func (l apiLink) link() IssueLink {
	out := IssueLink{ID: l.ID, Type: l.Type.Name, Relation: l.Type.Outward}
	other := l.OutwardIssue
	if other == nil {
		out.Relation, other = l.Type.Inward, l.InwardIssue
	}
	if other != nil {
		out.Key, out.Summary, out.Status = other.Key, other.Fields.Summary, other.Fields.Status.Name
		out.StatusCategory = category(other.Fields.Status.StatusCategory.Key)
	}
	return out
}

// Watch adds someone to an issue's watchers: you, when accountID is "".
func (c *Client) Watch(ctx context.Context, key, accountID string) error {
	var body any
	if accountID != "" {
		body = accountID // Jira takes the ID alone, as a JSON string
	}
	return c.change(ctx, http.MethodPost, "issue/"+url.PathEscape(key)+"/watchers", body, nil)
}

func (c *Client) Unwatch(ctx context.Context, key, accountID string) error {
	path := "issue/" + url.PathEscape(key) + "/watchers?" + url.Values{"accountId": {accountID}}.Encode()
	return c.change(ctx, http.MethodDelete, path, nil, nil)
}

// Work is time spent on an issue.
type Work struct {
	// Spent is in Jira's format, such as 1h 30m.
	Spent   string
	Started time.Time
	Comment json.RawMessage
	// Remaining is the new estimate of what's left, or "" for Jira to take Spent off it.
	Remaining string
}

func (c *Client) LogWork(ctx context.Context, key string, w Work) error {
	body := map[string]any{"timeSpent": w.Spent, "started": w.Started.Format("2006-01-02T15:04:05.000-0700")}
	if w.Comment != nil {
		body["comment"] = w.Comment
	}
	q := url.Values{"adjustEstimate": {"auto"}}
	if w.Remaining != "" {
		q = url.Values{"adjustEstimate": {"new"}, "newEstimate": {w.Remaining}}
	}
	return c.change(ctx, http.MethodPost, "issue/"+url.PathEscape(key)+"/worklog?"+q.Encode(), body, nil)
}

// Time is an issue's estimate and time spent, in Jira's format, such as 1d 2h. Each
// is "" when there's none.
type Time struct {
	Estimate  string `json:"estimate"`
	Remaining string `json:"remaining"`
	Spent     string `json:"spent"`
}
