package search

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func texts(ps []piece) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.text)
	}
	return out
}

func TestChunkFrontMatterDroppedAndEmptyGivesNothing(t *testing.T) {
	if got := chunk("---\na: 1\n---\n", defaultSize, ""); got != nil {
		t.Fatalf("got %v", got)
	}
	want := []piece{{text: "hello"}}
	if got := chunk("---\na: 1\n---\nhello", defaultSize, ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestChunkNewHeadingStartsAPieceAndCarriesItsHeading(t *testing.T) {
	got := chunk("intro\n\n## One\n\nfirst\n\n## Two\n\nsecond", defaultSize, "")
	want := []piece{
		{text: "intro"},
		{text: "## One\n\nfirst", heading: "One", context: "One"},
		{text: "## Two\n\nsecond", heading: "Two", context: "Two"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestChunkParagraphsGatheredLongOneCutHeadingRepeated(t *testing.T) {
	long := strings.Repeat("x", 25)
	got := chunk("# H\n\naaaa\n\nbbbb\n\n"+long, 12, "")
	want := []string{"# H\n\naaaa", "# H\nbbbb", "# H\n" + strings.Repeat("x", 12), "# H\n" + strings.Repeat("x", 12), "# H\nx"}
	if !reflect.DeepEqual(texts(got), want) {
		t.Fatalf("got %q", texts(got))
	}
	for _, p := range got {
		if p.heading != "H" {
			t.Fatalf("heading %q", p.heading)
		}
	}
}

func TestChunkBreadcrumbIsTitleAndHeadingsAbove(t *testing.T) {
	got := chunk("intro\n\n# Guide\n\na\n\n## Install\n\nb\n\n### Linux\n\nc\n\n## Use\n\nd\n\n# Other\n\ne", defaultSize, "Docs")
	var ctxs []string
	for _, p := range got {
		ctxs = append(ctxs, p.context)
	}
	want := []string{"", "Docs › Guide", "Docs › Guide › Install", "Docs › Guide › Install › Linux", "Docs › Guide › Use", "Docs › Other"}
	if !reflect.DeepEqual(ctxs, want) {
		t.Fatalf("got %q", ctxs)
	}
}

func TestChunkCodeFenceHashIsNotAHeading(t *testing.T) {
	got := chunk("# H\n\n```\nx\n\n# comment\n```", defaultSize, "")
	if len(got) != 1 || got[0].heading != "H" {
		t.Fatalf("got %v", got)
	}
}

func TestTail(t *testing.T) {
	for _, c := range []struct {
		text string
		n    int
		want string
	}{
		{"One two. Three four five. Six seven eight nine.", 30, "Six seven eight nine."},
		{"alpha beta gamma delta epsilon", 14, "delta epsilon"},
		{"alpha beta gamma delta epsilon", 13, "delta epsilon"},
		{"alpha beta gamma delta epsilon", 10, "epsilon"},
		{"short", 10, ""},
		{"abcdefghijklmnopqrstuvwxyz", 5, ""},
	} {
		if got := tail(c.text, c.n); got != c.want {
			t.Errorf("tail(%q, %d) = %q, want %q", c.text, c.n, got, c.want)
		}
	}
}

func para(w string) string { return fmt.Sprintf("%s one. %s two. %s three. %s four.", w, w, w, w) }

func TestChunkPieceOpensWithEndOfPreviousUnderOneHeading(t *testing.T) {
	got := chunk("# H\n\n"+para("alpha")+"\n\n"+para("beta")+"\n\n"+para("gamma"), 60, "")
	want := []string{"# H\n\n" + para("alpha"), "# H\nfour.\n\n" + para("beta"), "# H\nfour.\n\n" + para("gamma")}
	if !reflect.DeepEqual(texts(got), want) {
		t.Fatalf("got %q", texts(got))
	}
}

func TestChunkNoOverlapAcrossAHeading(t *testing.T) {
	got := chunk("# A\n\n"+para("alpha")+"\n\n# B\n\n"+para("beta"), 60, "")
	want := []string{"# A\n\n" + para("alpha"), "# B\n\n" + para("beta")}
	if !reflect.DeepEqual(texts(got), want) {
		t.Fatalf("got %q", texts(got))
	}
}

func TestChunkHeadingRightAfterTextStartsAPiece(t *testing.T) {
	got := chunk("intro\n## One\nfirst", defaultSize, "")
	want := []piece{{text: "intro"}, {text: "## One\nfirst", heading: "One", context: "One"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestChunkCRLFHeadingsAreHeadings(t *testing.T) {
	got := chunk("intro\r\n\r\n## One\r\n\r\nfirst", defaultSize, "")
	want := []piece{{text: "intro"}, {text: "## One\n\nfirst", heading: "One", context: "One"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestChunkLongParagraphOpeningWithHeadingDoesNotRepeatIt(t *testing.T) {
	got := chunk("## One\n"+strings.Repeat("word ", 10), 20, "")
	if len(got) < 2 {
		t.Fatalf("got %q", texts(got))
	}
	if n := strings.Count(got[0].text, "## One"); n != 1 {
		t.Fatalf("heading appears %d times in %q", n, got[0].text)
	}
	if !strings.HasPrefix(got[1].text, "## One\n") {
		t.Fatalf("second piece lost its heading: %q", got[1].text)
	}
}

func TestChunkFenceHashAfterTextIsNotAHeading(t *testing.T) {
	got := chunk("# H\n\ntext\n```\n# comment\n```", defaultSize, "")
	if len(got) != 1 {
		t.Fatalf("got %q", texts(got))
	}
}

// A heading that ends with a space and has no text under it stopped the whole core (2026-12-24): the piece was trimmed,
// the heading it began with was not.
func TestChunkAHeadingWithATrailingSpaceAndNothingUnderIt(t *testing.T) {
	for _, body := range []string{
		"# Test\n\nText.\n\n## Empty \n## After\n\nMore.\n",
		"# Test\n\nText.\n\n## Empty \n\n## After\n\nMore.\n",
		"# A\t\n# B\u00a0\n",
	} {
		pieces := chunk(body, defaultSize, "Test")
		if len(pieces) < 2 {
			t.Errorf("%q: %d pieces", body, len(pieces))
		}
		for _, p := range pieces {
			if p.heading != strings.TrimSpace(p.heading) {
				t.Errorf("%q: the heading keeps its trailing space: %q", body, p.heading)
			}
		}
	}
}

// Any text is cut without a panic and without losing a word, however its headings, fences, blank lines and spaces fall.
func TestChunkTakesAnyText(t *testing.T) {
	parts := []string{"#", "##", " ", "  ", "\t", "\n", "\n\n", "\r\n", "```", "- ", "word", "perché", "\u00a0", "\u2028", ". ", "|", "\xff", "日本語", strings.Repeat("x", 40), strings.Repeat("y ", 30)}
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range 20000 {
		var b strings.Builder
		for range 1 + rng.IntN(24) {
			b.WriteString(parts[rng.IntN(len(parts))])
		}
		body := b.String()
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("text %d, %q: %v", i, body, r)
				}
			}()
			var all strings.Builder
			for _, p := range chunk(body, 60, "Title") {
				all.WriteString(p.text + "\n")
			}
			for _, w := range strings.Fields(body) {
				// a run longer than half a piece may be cut in two; a word never
				if utf8.ValidString(w) && utf8.RuneCountInString(w) <= 20 && !strings.Contains(all.String(), w) {
					t.Fatalf("text %d, %q: %q is in no piece", i, body, w)
				}
			}
		}()
	}
}

// A blank line with a space before the heading does not hide that the piece begins with it: it is not written twice.
func TestChunkAHeadingAfterABlankLineWithASpaceIsNotRepeated(t *testing.T) {
	if got := texts(chunk("intro\n\n \n## One\n\nfirst", defaultSize, "")); !reflect.DeepEqual(got, []string{"intro", "## One\n\nfirst"}) {
		t.Fatalf("got %q", got)
	}
}
