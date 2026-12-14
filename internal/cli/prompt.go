package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// Prompter asks the person at the terminal.
type Prompter interface {
	Ask(question string) (string, error)
	// Secret doesn't show what's typed.
	Secret(question string) (string, error)
	// Choose returns the index of the chosen option.
	Choose(question string, options []string) (int, error)
}

// Terminal asks on a real terminal. Questions go to Out, which should be standard error.
type Terminal struct {
	// Ctx ends a question when it's cancelled, as Ctrl-C does.
	Ctx context.Context
	In  *os.File
	Out io.Writer

	lines *bufio.Reader
}

func (t *Terminal) Ask(question string) (string, error) {
	_, _ = fmt.Fprintf(t.Out, "%s: ", question)
	if t.lines == nil {
		t.lines = bufio.NewReader(t.In)
	}
	return t.answer(func() (string, error) { return t.lines.ReadString('\n') })
}

func (t *Terminal) Secret(question string) (string, error) {
	_, _ = fmt.Fprintf(t.Out, "%s (hidden): ", question)
	fd := int(t.In.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	s, err := t.answer(func() (string, error) {
		b, err := term.ReadPassword(fd)
		return string(b), err
	})
	// When cancelled, ReadPassword is still waiting and hasn't turned echo back on.
	_ = term.Restore(fd, state)
	_, _ = fmt.Fprintln(t.Out)
	return s, err
}

func (t *Terminal) answer(read func() (string, error)) (string, error) {
	type result struct {
		s   string
		err error
	}
	done := make(chan result, 1)
	go func() {
		s, err := read()
		done <- result{s, err}
	}()
	select {
	case <-t.Ctx.Done():
		return "", t.Ctx.Err()
	case r := <-done:
		if errors.Is(r.err, io.EOF) {
			return "", usagef("no answer given")
		}
		return strings.TrimSpace(r.s), r.err
	}
}

func (t *Terminal) Choose(question string, options []string) (int, error) {
	for i, o := range options {
		_, _ = fmt.Fprintf(t.Out, "  %d. %s\n", i+1, o)
	}
	for {
		s, err := t.Ask(fmt.Sprintf("%s (1-%d)", question, len(options)))
		if err != nil {
			return 0, err
		}
		if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= len(options) {
			return n - 1, nil
		}
	}
}
