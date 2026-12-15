package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

// Attachment is a file on an issue. Its field names are what --json prints, so they
// have to stay the same between releases.
type Attachment struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	MimeType string    `json:"mimeType"`
	Created  time.Time `json:"created"`
	Author   *User     `json:"author"`
}

type apiAttachment struct {
	ID       string
	Filename string
	Size     int64
	MimeType string
	Created  apiTime
	Author   *apiUser
}

func (in apiAttachment) attachment() Attachment {
	out := Attachment{ID: in.ID, Name: in.Filename, Size: in.Size, MimeType: in.MimeType, Created: in.Created.Time}
	if in.Author != nil {
		u := in.Author.user()
		out.Author = &u
	}
	return out
}

// AttachmentLimit is the largest file the site takes, or 0 when it takes none.
func (c *Client) AttachmentLimit(ctx context.Context) (int64, error) {
	var out struct {
		Enabled     bool
		UploadLimit int64
	}
	if err := c.get(ctx, "read:jira-work", "attachment/meta", nil, &out); err != nil {
		return 0, err
	}
	if !out.Enabled {
		return 0, nil
	}
	return out.UploadLimit, nil
}

// Attachments returns an issue's files, oldest first.
func (c *Client) Attachments(ctx context.Context, key string) ([]Attachment, error) {
	var in struct {
		Fields struct{ Attachment []apiAttachment }
	}
	if err := c.get(ctx, "read:jira-work", "issue/"+url.PathEscape(key), url.Values{"fields": {"attachment"}}, &in); err != nil {
		return nil, err
	}
	out := []Attachment{}
	for _, a := range in.Fields.Attachment {
		out = append(out, a.attachment())
	}
	return out, nil
}

// transfer is the HTTP client for files, which can take longer than other requests;
// the context still ends them.
func (c *Client) transfer() *http.Client {
	h := *c.HTTP
	h.Timeout = 0
	return &h
}

// Attach adds a file to an issue, reading size bytes from r as it goes. It isn't
// tried again when Jira is busy, as r can't be read twice.
func (c *Client) Attach(ctx context.Context, key, name string, r io.Reader, size int64) (Attachment, error) {
	var head bytes.Buffer
	w := multipart.NewWriter(&head)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name)))
	h.Set("Content-Type", "application/octet-stream")
	if _, err := w.CreatePart(h); err != nil {
		return Attachment{}, err
	}
	tail := "\r\n--" + w.Boundary() + "--\r\n"
	body := io.MultiReader(bytes.NewReader(head.Bytes()), io.LimitReader(r, size), strings.NewReader(tail))
	req, err := c.newRequest(ctx, http.MethodPost, "/rest/api/3/issue/"+url.PathEscape(key)+"/attachments", body)
	if err != nil {
		return Attachment{}, err
	}
	req.ContentLength = int64(head.Len()) + size + int64(len(tail))
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-Atlassian-Token", "no-check") // Jira refuses uploads without it
	resp, err := c.transfer().Do(req)
	if err != nil {
		return Attachment{}, request{changes: true}.unsure(err)
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Attachment{}, request{changes: true}.unsure(err)
	}
	if resp.StatusCode >= 300 {
		return Attachment{}, c.failure(resp.StatusCode, answer, "write:jira-work")
	}
	var out []apiAttachment
	if err := json.Unmarshal(answer, &out); err != nil || len(out) != 1 {
		return Attachment{}, fmt.Errorf("unexpected answer from %s: %s", c.Host, answer)
	}
	return out[0].attachment(), nil
}

// Download writes an attachment's content to w.
func (c *Client) Download(ctx context.Context, id string, w io.Writer) error {
	// Without redirect=false, Jira sends the file from another address, which needs no
	// login; this keeps the credentials on the one Jira gave them for.
	req, err := c.newRequest(ctx, http.MethodGet, "/rest/api/3/attachment/content/"+url.PathEscape(id)+"?redirect=false", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "*/*")
	resp, err := c.transfer().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		answer, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return c.failure(resp.StatusCode, answer, "read:jira-work")
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

func (c *Client) DeleteAttachment(ctx context.Context, id string) error {
	return c.change(ctx, http.MethodDelete, "attachment/"+url.PathEscape(id), nil, nil)
}
