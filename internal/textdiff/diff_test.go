package textdiff

import "testing"

func TestLines(t *testing.T) {
	a := "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\n"
	b := "one\ntwo\nTHREE\nfour\nfive\nsix\nseven\neight\nnine\n"
	want := "@@ line 2 @@\n  two\n- three\n+ THREE\n  four\n@@ line 8 @@\n  eight\n+ nine\n"
	if got := Lines(a, b, 1); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := Lines(a, a, 3); got != "" {
		t.Errorf("same texts: %q", got)
	}
	if got := Lines("", "x\n", 3); got != "@@ line 1 @@\n+ x\n" {
		t.Errorf("from nothing: %q", got)
	}
}
