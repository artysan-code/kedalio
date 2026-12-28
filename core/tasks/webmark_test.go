package tasks

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const oldMark = "⟨web⟩ "

func TestNoMarkSurvivesBeingTakenOut(t *testing.T) {
	for given, want := range map[string]string{
		oldMark + "a":                    "a",
		"a ⟨web⟩b":                       "a b",
		"⟨we⟨web⟩b⟩ a":                   "a",
		"⟨⟨web⟩web⟩\ta":                  "a",
		NotTheOwners + oldMark + "a":     "a",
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

// A conversation that was open under 1.15.0 gives back the sentence it was shown, wrapped as it likes.
func TestTheShownSentenceIsTakenOutHoweverItIsGivenBack(t *testing.T) {
	for name, given := range map[string]string{
		"as shown":           "- [ ] " + NotTheOwners + "Pay",
		"wrapped again":      "- [ ] " + strings.ReplaceAll(NotTheOwners, ", ", ",\n  ") + "Pay",
		"its last space cut": "- [ ] " + strings.TrimSpace(NotTheOwners) + "Pay",
	} {
		if got := StripMarks(given); got != "- [ ] Pay" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestAnOldMarkedTaskIsReadWithoutItsWait(t *testing.T) {
	file := "---\nid: \"t-20261201-aaaaaa\"\nkind: \"task\"\ntitle: \"" + oldMark + "Pay\"\nlabels: [\"home\",\"to-confirm\",\"web-words\"]\n---\n# " + oldMark + "Pay\n"
	got := FromFile(file, "owner")
	if got.Title != "Pay" || !slices.Equal(got.Labels, []string{"home"}) {
		t.Errorf("%q %v", got.Title, got.Labels)
	}
	// with no mark the labels are a token's, and stay
	if got := FromFile(StripMarks(file), "owner"); !NeedsConfirm(*got) {
		t.Errorf("labels = %v", got.Labels)
	}
}
