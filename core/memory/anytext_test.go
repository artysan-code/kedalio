package memory

import (
	"math/rand/v2"
	"strconv"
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

// A whole text pasted as the question is answered in a moment: every run of its words was tried as a page's name, which for
// two thousand words is two million names of a thousand words each.
func TestRecallATextPastedAsTheQuestionIsAnsweredInAMoment(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "persone/marta-rossi.md", pageOf("Marta Rossi", "Marta è allergica alle noci."))
	var b strings.Builder
	b.WriteString("riassumi per Marta Rossi: ")
	for i := range 6000 {
		b.WriteString("parola" + strconv.Itoa(i) + " ")
	}
	began := time.Now()
	inTime(t, "recall of 6,000 words", func() {
		a := recall(t, s, ix, b.String(), RecallOptions{})
		if len(a.Pages) == 0 || a.Pages[0].Path != "persone/marta-rossi.md" {
			t.Errorf("the page it names is not first: %v", shown(a))
		}
	})
	if d := time.Since(began); d > 3*time.Second {
		t.Errorf("it took %v", d)
	}
}
