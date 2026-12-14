package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWindowedEditorsAreToldToWait(t *testing.T) {
	for in, want := range map[string]string{
		"code":                    "code --wait",
		"/usr/local/bin/code":     "/usr/local/bin/code --wait",
		"code -n":                 "code -n --wait",
		"code --wait":             "code --wait",
		"code -w":                 "code -w",
		`C:\Program\bin\code.cmd`: `C:\Program\bin\code.cmd --wait`,
		"cursor":                  "cursor --wait",
		"idea":                    "idea --wait",
		"goland.sh":               "goland.sh --wait",
		"pycharm64.exe":           "pycharm64.exe --wait",
		"subl":                    "subl --wait",
		"zed":                     "zed --wait",
		"kate":                    "kate --block",
		"gvim":                    "gvim -f",
		"vim":                     "vim",
		"my-code":                 "my-code",
	} {
		if got, _ := waiting(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// script makes an editor out of a shell script. The file to edit is $1.
func script(t *testing.T, body string) func(string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	f := filepath.Join(t.TempDir(), "editor")
	if err := os.WriteFile(f, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return func(name string) string {
		if name == "EDITOR" {
			return f
		}
		return ""
	}
}

func TestEditorSavesAndCloses(t *testing.T) {
	e := FileEditor{Getenv: script(t, `echo more >> "$1"`), Err: &bytes.Buffer{}, Ask: func(q string) (string, error) {
		t.Errorf("asked %q", q)
		return "", nil
	}}
	got, err := e.Edit(context.Background(), "text\n")
	if err != nil || got != "text\nmore\n" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestAnUnknownEditorThatReturnsBeforeItIsSaved(t *testing.T) {
	seen := filepath.Join(t.TempDir(), "seen")
	asked := ""
	e := FileEditor{Getenv: script(t, `echo "$1" > `+seen), Err: &bytes.Buffer{}}
	e.Ask = func(q string) (string, error) { // it's saved while the question is waiting
		asked = q
		path, err := os.ReadFile(seen)
		if err != nil {
			return "", err
		}
		return "", os.WriteFile(strings.TrimSpace(string(path)), []byte("edited\n"), 0o600)
	}
	got, err := e.Edit(context.Background(), "text\n")
	if err != nil || got != "edited\n" {
		t.Errorf("got %q, %v", got, err)
	}
	has(t, asked, "press Enter")
}

func TestATerminalEditorClosedWithoutChangesAsksNothing(t *testing.T) {
	getenv := script(t, "exit 0")
	vim := filepath.Join(t.TempDir(), "vim")
	if err := os.Rename(getenv("EDITOR"), vim); err != nil {
		t.Fatal(err)
	}
	e := FileEditor{Getenv: func(string) string { return vim }, Err: &bytes.Buffer{}, Ask: func(q string) (string, error) {
		t.Errorf("asked %q", q)
		return "", nil
	}}
	if got, err := e.Edit(context.Background(), "text\n"); err != nil || got != "text\n" {
		t.Errorf("got %q, %v", got, err)
	}
}
