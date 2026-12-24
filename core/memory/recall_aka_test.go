package memory

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"kedalio/core/memory/search"
)

func TestInheritedTerms(t *testing.T) {
	terms := []string{"qualifier", "pricing", "decision"}
	cases := map[string]struct {
		aka  []string
		want map[string]bool
	}{
		"one word":      {[]string{"Qualifier"}, map[string]bool{"qualifier": true}},
		"case":          {[]string{"QUALIFIER", "Other"}, map[string]bool{"qualifier": true}},
		"phrase":        {[]string{"Pricing decision tool"}, map[string]bool{"pricing": true, "decision": true}},
		"stem":          {[]string{"Decisions"}, map[string]bool{"decision": true}},
		"none":          {[]string{"Other"}, map[string]bool{}},
		"no aka":        {nil, map[string]bool{}},
		"not the words": {[]string{"Price"}, map[string]bool{}},
	}
	for name, c := range cases {
		if got := inheritedTerms(c.aka, terms, nil); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func akaHub(t *testing.T) (*Store, *search.Index) {
	s, ix := recallStore(t)
	write(t, s, "projects/acme/lead-tool.md", "---\naka: [Qualifier]\n---\n# Lead tool\n\nScores incoming leads for the sales team.\n")
	write(t, s, "projects/acme/lead-tool/decisions-pricing.md", pageOf("Decisions", "The pricing decision: flat monthly fee. "+strings.Repeat("Customers asked for a simpler plan and the team agreed on a monthly fee. ", 30)))
	write(t, s, "projects/acme/lead-tool/notes.md", pageOf("Notes", "Meeting notes about the weekly demo."))
	write(t, s, "notes/gardening.md", pageOf("Gardening", "Tomatoes and basil."))
	return s, ix
}

func TestRecallAHubsAkaLiftsItsFolderSubpageForTheOtherWordsOfTheQuestion(t *testing.T) {
	sub := "projects/acme/lead-tool/decisions-pricing.md"
	s, ix := akaHub(t)
	got := shown(recall(t, s, ix, "Qualifier pricing decision", RecallOptions{Budget: 4000}))
	if i := slices.Index(got, sub); i < 0 || i > 1 {
		t.Errorf("the subpage is not in the top 2: %v", got)
	}
	if slices.Contains(got, "projects/acme/lead-tool/notes.md") {
		t.Errorf("a sibling the question does not ask for: %v", got)
	}
}

func TestFolderChild(t *testing.T) {
	for child, want := range map[string]bool{
		"projects/acme/lead-tool/notes.md":      true,
		"projects/acme/lead-tool/deep/notes.md": false,
		"projects/acme/lead-tool-old/notes.md":  false,
		"projects/acme/lead-tool.md":            false,
	} {
		if got := folderChild("projects/acme/lead-tool.md", child); got != want {
			t.Errorf("%s: %v", child, got)
		}
	}
}

func TestRecallTheAkaAloneNamesTheHubAndFloodsNothing(t *testing.T) {
	s, ix := akaHub(t)
	got := shown(recall(t, s, ix, "Qualifier", RecallOptions{Budget: 4000}))
	if len(got) == 0 || got[0] != "projects/acme/lead-tool.md" {
		t.Fatalf("hub first: %v", got)
	}
	for _, p := range got[1:] {
		if strings.HasPrefix(p, "projects/acme/lead-tool/") {
			t.Errorf("a subpage floods the answer: %v", got)
		}
	}
}

func TestRecallTheFolderAkaSettingDecidesWhetherTheSubpageIsLifted(t *testing.T) {
	s, ix := akaHub(t)
	sub := "projects/acme/lead-tool/decisions-pricing.md"
	// one seed only: the hub, so the subpage is no search seed and only the aka can bring it in
	w := DefaultRecallWeights
	w.Seeds = 1
	on := shown(recall(t, s, ix, "Qualifier pricing decision", RecallOptions{Budget: 4000, Weights: &w}))
	if i := slices.Index(on, sub); i < 0 || i > 1 {
		t.Errorf("default: %v", on)
	}
	w.FolderAka = 0
	if off := shown(recall(t, s, ix, "Qualifier pricing decision", RecallOptions{Budget: 4000, Weights: &w})); slices.Contains(off, sub) {
		t.Errorf("FolderAka=0: %v", off)
	}
}
