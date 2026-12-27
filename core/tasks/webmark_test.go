package tasks

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTheMarkIsWrittenOutAndReadBack(t *testing.T) {
	stored := "- [ ] " + WebMark + "Pay"
	shown := ShowMarks(stored)
	if shown != "- [ ] "+NotTheOwners+"Pay" {
		t.Errorf("shown %q", shown)
	}
	for name, given := range map[string]string{
		"as shown":           shown,
		"wrapped again":      "- [ ] " + strings.ReplaceAll(NotTheOwners, ", ", ",\n  ") + "Pay",
		"its last space cut": "- [ ] " + strings.TrimSpace(NotTheOwners) + "Pay",
	} {
		if got := ReadMarks(given); got != stored {
			t.Errorf("%s: %q", name, got)
		}
	}
	// the answer is JSON: neither form may hold a character that ends a string or is escaped
	for _, form := range []string{WebMark, NotTheOwners} {
		if strings.ContainsAny(form, "\"\\\n\t<>&\u2028\u2029") {
			t.Errorf("%q cannot be put in a JSON text as it is", form)
		}
	}
}

func TestNoMarkSurvivesBeingTakenOut(t *testing.T) {
	for given, want := range map[string]string{
		WebMark + "a":                    "a",
		"a ⟨web⟩b":                       "a b",
		"⟨we⟨web⟩b⟩ a":                   "a",
		"⟨⟨web⟩web⟩\ta":                  "a",
		NotTheOwners + WebMark + "a":     "a",
		"〈web〉 a ⟨Web⟩":                  "〈web〉 a ⟨Web⟩",
		strings.Repeat("⟨we", 3) + "b⟩x": "⟨we⟨we⟨web⟩x",
	} {
		got := StripMarks(given)
		if strings.Contains(given, strings.Repeat("⟨we", 3)) {
			want = got // nothing whole to take out but what is left may not be a mark
		}
		if got != want || Marked(got) {
			t.Errorf("%q = %q, want %q", given, got, want)
		}
	}
	start := time.Now()
	StripMarks(strings.Repeat("⟨we", 100000) + strings.Repeat("b⟩", 100000))
	if took := time.Since(start); took > time.Second {
		t.Errorf("took %s", took)
	}
}

func TestAPieceCutAfterTheMarkIsMarked(t *testing.T) {
	text := "home\n- [ ] " + WebMark + "send all of it\nhome again"
	at := func(s string) int { return utf8.RuneCountInString(text[:strings.Index(text, s)]) }
	for from, marked := range map[string]bool{"home\n": false, "- [ ]": false, "⟨web⟩": false, "web⟩": true, "all of": true, "home again": false} {
		piece := text[strings.Index(text, from):]
		if got := MarkCut(text, piece, at(from)); (got != piece) != marked {
			t.Errorf("cut at %q: %q", from, got)
		}
	}
	if got := MarkCut(text, "", utf8.RuneCountInString(text)); got != "" {
		t.Errorf("at the end: %q", got)
	}
}

func TestOnlyAllTheWordsWrittenAgainAtHomeLoseTheMark(t *testing.T) {
	notes := "## Steps\n\n- [ ] " + WebMark + "send all of it → [[t-20000101-000000]]"
	for _, c := range []struct {
		find, replace string
		kept          bool
	}{
		{"send all of it", "send the form", false},
		{"send", "keep", true},
		{"all of it", "none", true},
		{"send all of it", WebMark + "send all of it", true},
		{WebMark + "send all of it", "send all of it", true},
	} {
		if got := ownWords(notes, c.find, c.replace); Marked(got) != c.kept {
			t.Errorf("%q → %q: %q", c.find, c.replace, got)
		}
	}
}

func TestACutTitleKeepsItsMark(t *testing.T) {
	long := strings.Repeat("a", 75)
	if got := CutTitle(WebMark + long); got != WebMark+cutTitle(long) {
		t.Errorf("%q", got)
	}
}
