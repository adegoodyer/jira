package cli

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/adegoodyer/jira/internal/jiratest"
)

// The README's Log in section has to name every scope the commands need, and no
// others. The fake refuses any request whose token lacks the scope Jira wants for it,
// and every test's token has AllScopes, so that's what the commands need.
func TestReadmeNamesTheScopes(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	start := strings.Index(readme, "\n## Log in")
	end := strings.Index(readme[start+1:], "\n## ")
	if start < 0 || end < 0 {
		t.Fatal("no Log in section in the README")
	}
	var named []string
	for _, m := range regexp.MustCompile("`((?:read|write|manage|delete):[a-z:.-]+)`").FindAllStringSubmatch(readme[start:start+1+end], -1) {
		if !slices.Contains(named, m[1]) {
			named = append(named, m[1])
		}
	}
	need := slices.Clone(jiratest.AllScopes)
	slices.Sort(named)
	slices.Sort(need)
	if !slices.Equal(named, need) {
		t.Errorf("the README names:\n  %s\nthe commands need:\n  %s", strings.Join(named, " "), strings.Join(need, " "))
	}
}
