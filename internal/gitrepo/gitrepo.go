// Package gitrepo reads the branch of the git repository you're in, and keeps
// settings in that repository's own git config.
package gitrepo

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

type Repo struct{ Dir string }

func (r Repo) git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.Dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// Exists says whether Dir is inside a git repository.
func (r Repo) Exists(ctx context.Context) bool {
	_, err := r.git(ctx, "rev-parse", "--git-dir")
	return err == nil
}

// Branch is the current branch, or "" outside a repository or with no branch checked out.
func (r Repo) Branch(ctx context.Context) string {
	b, err := r.git(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return b
}

// Get returns a setting, or "" when it isn't set.
func (r Repo) Get(ctx context.Context, name string) string {
	v, err := r.git(ctx, "config", "--local", "--get", "jira."+name)
	if err != nil {
		return ""
	}
	return v
}

func (r Repo) Set(ctx context.Context, name, value string) error {
	_, err := r.git(ctx, "config", "--local", "jira."+name, value)
	return err
}

func (r Repo) Unset(ctx context.Context, name string) error {
	_, err := r.git(ctx, "config", "--local", "--unset-all", "jira."+name)
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 5 { // wasn't set
		return nil
	}
	return err
}

// HasBranch says whether a local branch exists.
func (r Repo) HasBranch(ctx context.Context, name string) bool {
	_, err := r.git(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+name)
	return err == nil
}

// Switch changes to a branch, making it first if create is true.
func (r Repo) Switch(ctx context.Context, name string, create bool) error {
	args := []string{"switch", "--quiet", name}
	if create {
		args = []string{"switch", "--quiet", "--create", name}
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.Dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return nil
}

// ValidBranch says whether git would accept a branch name. Without git, it says yes.
func ValidBranch(ctx context.Context, name string) bool {
	err := exec.CommandContext(ctx, "git", "check-ref-format", "--branch", name).Run()
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return false
	}
	return true
}
