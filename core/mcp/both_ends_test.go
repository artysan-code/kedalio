package mcp

import (
	"fmt"
	"strings"
	"testing"
)

// `remember` adds at the end of a page: of a long one a session gets what was said first and what was said last, and is told
// that something is missing between them.
func TestALongProjectPageKeepsBothEnds(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	body := "# Tern-shop\n\nThe web shop of Bob.\n\n- Orders close on Friday.\n- The deploy goes through FTP.\n"
	for i := range 60 {
		body += fmt.Sprintf("- Note %d on the shop and what was tried that day.\n", i)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "tern-shop.md", "body": body + "- The deploy goes through rsync now.\n"})
	text, err := r.srv.SessionText(ctx, "/home/alice/work/tern-shop")
	if err != nil {
		t.Fatal(err)
	}
	at := -1
	for _, want := range []string{"The web shop of Bob.", "Orders close on Friday.", "lines are missing here", "rsync now"} {
		i := strings.Index(text, want)
		if i <= at {
			t.Errorf("%q is missing or out of its order in:\n%s", want, text)
		}
		at = i
	}
}

func TestBothEnds(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("word ", 30))
	for name, c := range map[string]struct{ text, want string }{
		"a page that fits":        {"one two\nthree", "one two\nthree"},
		"one line longer than n":  {long, cutWords(long, 10)},
		"a last line of its own":  {"a b\n" + long, "a b\n[…]"},
		"a first line of its own": {long + "\na b", cutWords(long+"\na b", 10)},
	} {
		if got := bothEnds(c.text, 10); !strings.HasPrefix(got, c.want) || len(strings.Fields(got)) > 10+25 {
			t.Errorf("%s: %q", name, got)
		}
	}
}
