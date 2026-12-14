package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/cli/browser"
	"golang.org/x/term"

	"github.com/adegoodyer/jira/internal/cli"
	"github.com/adegoodyer/jira/internal/config"
)

// version is set when a release is built.
var version = ""

func main() { os.Exit(run()) }

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // a second Ctrl-C quits at once

	if version == "" {
		version = "dev"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		dir = "."
	}
	outTTY := term.IsTerminal(int(os.Stdout.Fd()))
	errTTY := term.IsTerminal(int(os.Stderr.Fd()))
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || width <= 0 {
		width = 80
	}
	app := &cli.App{
		In: os.Stdin, Out: os.Stdout, Err: os.Stderr,
		OutTTY: outTTY, Width: width,
		ErrTTY: errTTY, NoColor: os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb",
		Now: time.Now, Getenv: os.Getenv, Dir: dir,
		Transport: http.DefaultTransport, Keyring: config.SystemKeyring{},
		OpenURL: browser.OpenURL, Version: version,
	}
	if term.IsTerminal(int(os.Stdin.Fd())) && errTTY {
		prompt := &cli.Terminal{Ctx: ctx, In: os.Stdin, Out: os.Stderr}
		app.Prompt = prompt
		app.Edit = cli.FileEditor{Getenv: os.Getenv, Err: os.Stderr, Ask: prompt.Ask}.Edit
	}
	return cli.Run(ctx, app, os.Args[1:])
}
