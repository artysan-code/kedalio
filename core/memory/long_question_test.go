package memory

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"kedalio/core/memory/search"
)

// A whole text sent as a question gives as many names to look for as a page of it, and those of a question stay all.
func TestNamesOfALongQuestionAreBounded(t *testing.T) {
	if got := nameCandidates("where is the plan of the summer house"); !slices.Contains(got, "plan-of-the-summer-house") || len(got) != 1+7+6+5+4+3+2 {
		t.Errorf("%d names of a question: %v", len(got), got)
	}
	if n := len(nameCandidates(strings.Repeat("one two three four five ", 20000))); n > nameScan*nameWords {
		t.Errorf("%d names of a long text", n)
	}
}

func TestAQuestionIsReadUpToAPageOfText(t *testing.T) {
	short := "  where is the plan?\n"
	if got := search.Question(short); got != "where is the plan?" {
		t.Errorf("%q", got)
	}
	if got := search.Question(strings.Repeat("così è ", 5000)); len(got) > 8<<10 || !utf8.ValidString(got) {
		t.Errorf("%d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}
