package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// FileEditor opens text in the person's own editor, which is $VISUAL or $EDITOR.
type FileEditor struct {
	Getenv func(string) string
	Err    io.Writer
	// Ask is for an editor that returns before the file has been saved.
	Ask func(question string) (string, error)
}

// Edit returns the text as it was saved.
func (e FileEditor) Edit(ctx context.Context, text string) (string, error) {
	f, err := os.CreateTemp("", "jira-*.md")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	editor := strings.TrimSpace(e.Getenv("VISUAL"))
	if editor == "" {
		editor = strings.TrimSpace(e.Getenv("EDITOR"))
	}
	if editor == "" {
		editor = "vi"
		if runtime.GOOS == "windows" {
			editor = "notepad"
		}
	}
	command, kind := waiting(editor)
	if kind == windowed {
		_, _ = fmt.Fprintln(e.Err, "Save the file and close it in your editor to carry on")
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		parts := strings.Fields(command)
		cmd = exec.CommandContext(ctx, parts[0], append(parts[1:], f.Name())...)
	} else {
		// Through a shell, as editors are often set with options.
		cmd = exec.CommandContext(ctx, "sh", "-c", command+` "$1"`, "sh", f.Name())
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", errorf("the editor %q failed: %w", command, err)
	}
	b, err := os.ReadFile(f.Name())
	// It may have left the file open in a window, so being unchanged doesn't mean it's finished with.
	if err == nil && kind == unknown && string(b) == text && e.Ask != nil {
		if _, err := e.Ask("Nothing is saved yet. When you've saved the file in your editor, press Enter"); err != nil {
			return "", err
		}
		b, err = os.ReadFile(f.Name())
	}
	return string(b), err
}

type editorKind int

const (
	unknown  editorKind = iota
	terminal            // runs in the terminal until it's closed
	windowed            // opens a window, and has been told to wait for it
)

// waitOption is what makes an editor with its own window wait until the file is closed.
var waitOption = map[string]string{"kate": "--block", "gvim": "-f", "mvim": "-f", "neovide": "--no-fork"}

var terminalEditors = strings.Fields("vi vim nvim nano pico micro hx helix kak emacs emacsclient joe ne ed mcedit")

func init() {
	for _, name := range strings.Fields("code code-insiders codium vscodium code-oss cursor windsurf positron " +
		"idea goland pycharm webstorm phpstorm rubymine clion rider datagrip dataspell rustrover studio " +
		"subl sublime_text zed zeditor gedit mate bbedit xed") {
		waitOption[name] = "--wait"
	}
}

// waiting adds the option an editor needs to wait for the file to be closed.
func waiting(editor string) (string, editorKind) {
	parts := strings.Fields(editor)
	if len(parts) == 0 {
		return editor, unknown
	}
	name := strings.ToLower(parts[0][strings.LastIndexAny(parts[0], `/\`)+1:])
	for _, ending := range []string{".exe", ".cmd", ".bat", ".sh", "64"} {
		name = strings.TrimSuffix(name, ending)
	}
	if slices.Contains(terminalEditors, name) {
		return editor, terminal
	}
	option := waitOption[name]
	if option == "" {
		return editor, unknown
	}
	if slices.Contains(parts, option) || slices.Contains(parts, "-w") {
		return editor, windowed
	}
	return editor + " " + option, windowed
}

// keep saves text from the editor when it couldn't be used, so the typing isn't lost.
func (a *App) keep(text, key string, err error) error {
	f, ferr := os.CreateTemp(a.TempDir, "jira-"+key+"-*.md")
	if ferr != nil {
		return err
	}
	_, ferr = f.WriteString(text)
	if errors.Join(ferr, f.Close()) != nil {
		return err
	}
	return errorf("%w\nYour text is in %s", explain(err), f.Name())
}

// readText reads a file, or standard input for "-".
func (a *App) readText(path string) (string, error) {
	if path == "-" {
		b, err := io.ReadAll(a.In)
		return string(b), err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.Dir, path)
	}
	b, err := os.ReadFile(path)
	return string(b), err
}
