package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/jira/internal/jira"
	"github.com/adegoodyer/jira/internal/term"
)

// looksLikeIssue says whether an argument is meant as an issue rather than a file or
// an attachment: a key, a number or an address, and not a file that's there.
func (a *App) looksLikeIssue(arg string) bool {
	if _, err := os.Stat(a.path(arg)); err == nil {
		return false
	}
	_, value, _ := splitArgs([]string{arg})
	return value == ""
}

// path is a file's path, from the working directory.
func (a *App) path(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(a.Dir, name)
}

func (a *App) issueAttachCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "attach [<issue>] <file>...",
		Short: "Attach files to an issue",
		Long: `Attach files to an issue. - reads one from standard input, named with --name.
Without an issue, it's the one named in the current git branch.`,
		Example: `  jira issue attach ABC-123 screenshot.png app.log
  kubectl logs deploy/api | jira issue attach ABC-123 - --name api.log`,
		Args: args(1, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			issue := ""
			if len(args) > 1 && a.looksLikeIssue(args[0]) {
				issue, args = args[0], args[1:]
			}
			return explain(a.issueAttach(cmd.Context(), issue, args, name))
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "the `name` for a file read from standard input")
	return cmd
}

type upload struct {
	name string
	path string // "" for standard input
	data []byte // standard input's, read first to know its size
	size int64
}

func (a *App) issueAttach(ctx context.Context, issue string, files []string, name string) error {
	var uploads []upload
	for _, f := range files {
		if f == "-" {
			if name == "" {
				return usagef("a file from standard input needs a --name")
			}
			uploads = append(uploads, upload{name: name})
			continue
		}
		info, err := os.Stat(a.path(f))
		switch {
		case err != nil:
			return usagef("there's no file %s", f)
		case info.IsDir():
			return usagef("%s is a folder; attach the files in it", f)
		}
		uploads = append(uploads, upload{name: filepath.Base(f), path: a.path(f), size: info.Size()})
	}
	if name != "" && !slices.Contains(files, "-") {
		return usagef("--name is for - only; a file keeps its own name")
	}
	if len(slices.DeleteFunc(slices.Clone(files), func(f string) bool { return f != "-" })) > 1 {
		return usagef("standard input can only be read once")
	}
	_, c, key, err := a.open(ctx, issue)
	if err != nil {
		return err
	}
	limit, err := c.AttachmentLimit(ctx)
	if err != nil {
		return err
	}
	if limit == 0 {
		return errorf("%s doesn't take attachments", c.Host)
	}
	for i, u := range uploads {
		if u.path == "" {
			if uploads[i].data, err = io.ReadAll(io.LimitReader(a.In, limit+1)); err != nil {
				return err
			}
			uploads[i].size = int64(len(uploads[i].data))
		}
		if uploads[i].size > limit {
			return errorf("%s is %s, more than the %s %s takes", u.name, size(uploads[i].size), size(limit), c.Host)
		}
	}
	for _, u := range uploads {
		if err := u.send(ctx, c, key); err != nil {
			return missing(err, c, key)
		}
		a.done("Attached %s to %s (%s)", u.name, key, size(u.size))
	}
	return nil
}

func (u upload) send(ctx context.Context, c *jira.Client, key string) error {
	if u.path == "" {
		_, err := c.Attach(ctx, key, u.name, bytes.NewReader(u.data), u.size)
		return err
	}
	f, err := os.Open(u.path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = c.Attach(ctx, key, u.name, f, u.size)
	return err
}

// size is a number of bytes for a person to read.
func size(n int64) string {
	units := []string{"KB", "MB", "GB", "TB"}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	f, unit := float64(n)/1024, 0
	for f >= 1024 && unit < len(units)-1 {
		f, unit = f/1024, unit+1
	}
	return fmt.Sprintf("%.1f %s", f, units[unit])
}

// pickAttachments finds the attachments meant by names or IDs. With none, it's the
// only one, or all of them when all is set.
func pickAttachments(key string, atts []jira.Attachment, wanted []string, all bool) ([]jira.Attachment, error) {
	if len(atts) == 0 {
		return nil, errorf("%s has no attachments", key)
	}
	if all || len(wanted) == 0 && len(atts) == 1 {
		return atts, nil
	}
	if len(wanted) == 0 {
		lines := make([]string, len(atts))
		for i, at := range atts {
			lines[i] = fmt.Sprintf("  %s  %s  %s", at.ID, term.Line(at.Name), size(at.Size))
		}
		return nil, usagef("%s has %d attachments; name the ones you want, or use --all:\n%s", key, len(atts), strings.Join(lines, "\n"))
	}
	var out []jira.Attachment
	for _, w := range wanted {
		var found []jira.Attachment
		var ids []string
		for _, at := range atts {
			if at.ID == w || at.Name == w {
				found, ids = append(found, at), append(ids, at.ID)
			}
		}
		switch len(found) {
		case 0:
			return nil, errorf("%s has no attachment %q", key, w)
		case 1:
			if !slices.ContainsFunc(out, func(at jira.Attachment) bool { return at.ID == found[0].ID }) {
				out = append(out, found[0])
			}
		default:
			return nil, usagef("%d attachments are called %q; use an ID: %s", len(found), w, strings.Join(ids, ", "))
		}
	}
	return out, nil
}

func (a *App) issueDownloadCmd() *cobra.Command {
	var dir string
	var all, clobber bool
	cmd := &cobra.Command{
		Use:   "download [<issue>] [<name>...]",
		Short: "Download an issue's attachments",
		Long: `Download an issue's attachments by name or ID, or the only one when there's one,
and print where each is saved. Without an issue, it's the one named in the
current git branch.`,
		Example: `  jira issue download ABC-123 screenshot.png
  jira issue download ABC-123 --all --dir evidence`,
		RunE: func(cmd *cobra.Command, args []string) error {
			issue := ""
			if len(args) > 0 && a.looksLikeIssue(args[0]) {
				issue, args = args[0], args[1:]
			}
			if all && len(args) > 0 {
				return usagef("give names or --all, not both")
			}
			return explain(a.issueDownload(cmd.Context(), issue, args, all, dir, clobber))
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "download every attachment")
	cmd.Flags().StringVarP(&dir, "dir", "D", ".", "the `folder` to save them in, made if it isn't there")
	cmd.Flags().BoolVar(&clobber, "clobber", false, "replace files that are already there")
	return cmd
}

func (a *App) issueDownload(ctx context.Context, issue string, names []string, all bool, dir string, clobber bool) error {
	_, c, key, err := a.open(ctx, issue)
	if err != nil {
		return err
	}
	atts, err := c.Attachments(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	picked, err := pickAttachments(key, atts, names, all)
	if err != nil {
		return err
	}
	dir = a.path(dir)
	paths := make([]string, len(picked))
	for i, at := range picked {
		// Only the name: one from Jira could have a path in it.
		name := filepath.Base(filepath.Clean("/" + strings.ReplaceAll(at.Name, `\`, "/")))
		if name == "/" || name == "." {
			name = "attachment-" + at.ID
		}
		paths[i] = filepath.Join(dir, name)
		if _, err := os.Stat(paths[i]); err == nil && !clobber {
			return errorf("%s is already there; --clobber replaces it", name)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for i, at := range picked {
		if err := a.save(ctx, c, at.ID, paths[i]); err != nil {
			return err
		}
		a.printf("%s\n", paths[i])
	}
	return nil
}

// save downloads to a temporary file next to path, so nothing half written is left
// if it fails.
func (a *App) save(ctx context.Context, c *jira.Client, id, path string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".jira-download-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	err = c.Download(ctx, id, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (a *App) issueDetachCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "detach [<issue>] <name>...",
		Short: "Delete attachments from an issue",
		Long: `Delete attachments from an issue, by name or ID. It asks first, as they can't be
brought back. Without an issue, it's the one named in the current git branch.`,
		Example: `  jira issue detach ABC-123 old-screenshot.png`,
		Args:    args(1, 1<<20),
		RunE: func(cmd *cobra.Command, args []string) error {
			issue := ""
			if len(args) > 1 && a.looksLikeIssue(args[0]) {
				issue, args = args[0], args[1:]
			}
			return explain(a.issueDetach(cmd.Context(), issue, args, yes))
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask first")
	return cmd
}

func (a *App) issueDetach(ctx context.Context, issue string, names []string, yes bool) error {
	_, c, key, err := a.open(ctx, issue)
	if err != nil {
		return err
	}
	atts, err := c.Attachments(ctx, key)
	if err != nil {
		return missing(err, c, key)
	}
	picked, err := pickAttachments(key, atts, names, false)
	if err != nil {
		return err
	}
	list := make([]string, len(picked))
	for i, at := range picked {
		list[i] = term.Line(at.Name)
	}
	what := listOf(list, "attachment")
	if err := a.confirm(yes, "Deleting an attachment", fmt.Sprintf("Delete %s from %s?", what, key)); err != nil {
		return err
	}
	for _, at := range picked {
		if err := c.DeleteAttachment(ctx, at.ID); err != nil {
			return err
		}
	}
	a.done("Deleted %s from %s", what, key)
	return nil
}
