package memory

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"kedalio/core/memory/search"
)

func TestAkaReadsAListInlineInBlockOrAsOneName(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"inline":   {"---\naka: [Qualificatore, \"Qualificatore di contatti\"]\n---\n# X\n", []string{"Qualificatore", "Qualificatore di contatti"}},
		"block":    {"---\ntitle: X\naka:\n  - Alfa\n  - 'Beta gamma'\nkind: entity\n---\n# X\n", []string{"Alfa", "Beta gamma"}},
		"one":      {"---\naka: Alfa\n---\n# X\n", []string{"Alfa"}},
		"none":     {"---\ntitle: X\n---\n# X\n", nil},
		"no front": {"# X\n\naka: [not a field]\n", nil},
		"empty":    {"---\naka: []\n---\n# X\n", nil},
	} {
		if got := Aka(tc.body); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestLivePagesCarryTheirAkaAndRecallFindsAPageByIt(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "projects/lead-qualificator.md", "---\naka: [Qualificatore]\n---\n"+pageOf("Lead Qualificator", "Scores incoming leads.\n"))
	write(t, s, "notes/other.md", pageOf("Other", "Scores of a game.\n"))
	pages, err := s.LivePages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		if got := p.Aka; (p.Path == "projects/lead-qualificator.md") != (len(got) == 1 && got[0] == "Qualificatore") {
			t.Errorf("%s aka = %q", p.Path, got)
		}
	}
	ans, err := s.Recall(ctx, "Qualificatore", RecallOptions{Index: ix})
	if err != nil {
		t.Fatal(err)
	}
	if len(ans.Pages) == 0 || ans.Pages[0].Path != "projects/lead-qualificator.md" {
		t.Fatalf("recall by the alternative name = %+v", ans.Pages)
	}
	if strings.Contains(ans.Pages[0].Title, "Qualificatore") {
		t.Errorf("the displayed title took the aka: %q", ans.Pages[0].Title)
	}
}

// The index keeps the plain title (it is shown, and starts the breadcrumb); the aka stay findable by search.
func TestSearchShowsThePlainTitleAndStillFindsAPageByItsAka(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "projects/lead-qualificator.md", "---\naka: [Zorblax]\n---\n"+pageOf("Lead Qualificator", "Scores incoming leads.\n\n## Rules\n\nWeights.\n"))
	ans, err := ix.Search(ctx, "Zorblax", search.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ans.Results) != 1 || ans.Results[0].Path != "projects/lead-qualificator.md" {
		t.Fatalf("search by the aka = %+v", ans.Results)
	}
	r := ans.Results[0]
	if r.Title != "Lead Qualificator" {
		t.Errorf("Title = %q", r.Title)
	}
	for _, c := range r.Citations {
		if strings.Contains(c.Context, "Zorblax") {
			t.Errorf("Context = %q", c.Context)
		}
	}
}

func TestAkaIsCappedAndReadQuoteAware(t *testing.T) {
	var names []string
	for i := 0; i < 12; i++ {
		names = append(names, fmt.Sprintf("n%d", i))
	}
	long := strings.Repeat("é", 90)
	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"cap":        {"---\naka: [" + strings.Join(names, ", ") + "]\n---\n# X\n", names[:8]},
		"long":       {"---\naka: [" + long + ", b]\n---\n# X\n", []string{"b"}},
		"quoted":     {"---\naka: [\"A, B\", C]\n---\n# X\n", []string{"A, B", "C"}},
		"multi-line": {"---\naka: [a,\n  b]\nkind: x\n---\n# X\n", nil},
	} {
		if got := Aka(tc.body); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
