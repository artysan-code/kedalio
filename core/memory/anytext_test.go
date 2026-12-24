package memory

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// Any text can be written as a page and asked about: a page is what a person or a cloud client typed, and one that stops
// the core takes the whole memory down with it (2026-12-24, a heading with a space after it).
func TestAnyTextCanBeWrittenAndRecalled(t *testing.T) {
	s, ix := recallStore(t)
	parts := []string{"#", "## ", "### Titolo ", " ", "\t", "\n", "\n\n", "\r\n", "```", "- ", "* [ ] ", "parola", "perché", "\u00a0", "\u2028", ". ", "|",
		"[[", "]]", "[[note/x|y]]", "[[#", "---\n", "origin: ", "aka: [", "until: 2026-", "## Storia\n", "(fino al ", "- 2026-12-24 10:00 ", "日本語", "\x00", strings.Repeat("z", 1300), strings.Repeat("uno due ", 60)}
	rng := rand.New(rand.NewPCG(3, 4))
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for i := range 400 {
		var b strings.Builder
		for range 1 + rng.IntN(20) {
			b.WriteString(parts[rng.IntN(len(parts))])
		}
		body, q := b.String(), parts[rng.IntN(len(parts))]+" "+parts[rng.IntN(len(parts))]
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("text %d, %q asked %q: %v", i, body, q, r)
				}
			}()
			path := []string{"note/a.md", "note/b.md", "progetti/x/archivio/c.md", "progetti/x.md"}[i%4]
			if _, err := s.Write(ctx, path, body, "t"); err != nil {
				return // a refusal is an answer
			}
			inTime(t, "recall", func() {
				if _, err := s.Recall(ctx, q, RecallOptions{Index: ix, Now: now}); err != nil {
					t.Errorf("text %d, asked %q: %v", i, q, err)
				}
			})
		}()
	}
}

// inTime runs f and fails the test when it does not come back: a loop that never ends must not hang the suite.
func inTime(t *testing.T, name string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: no end after 10 s", name)
	}
}
