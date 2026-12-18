package memory

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestDiffersInNumberIsNarrowerThanDiffersInFact(t *testing.T) {
	for _, c := range []struct {
		a, b           string
		number, factOK bool
	}{
		{"Alice's rent is 800 euro a month", "Alice's rent is 850 euro a month", true, true},
		{"The visit is on 2026-03-04 at the clinic", "The visit is on 2026-04-04 at the clinic", true, true},
		// a stamp is when it was said, not what
		{"Alice's rent is 800 euro a month (2026-11-01)", "Alice's rent is 800 euro a month (2026-12-01)", false, false},
		{"2026-11-04 20:54 Alice's rent is 800 euro", "Alice's rent is 800 euro (2026-12-01)", false, false},
		// a name or a word is for DiffersInFact only
		{"Alice rents the flat from Bob", "Alice rents the flat from Carol", false, true},
	} {
		if got := DiffersInNumber(c.a, c.b); got != c.number {
			t.Errorf("DiffersInNumber(%q, %q) = %v", c.a, c.b, got)
		}
		if got := DiffersInFact(c.a, c.b); got != c.factOK {
			t.Errorf("DiffersInFact(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestAddedAndStayingFacts(t *testing.T) {
	before := "# Alice\n\nAlice lives in the old flat.\n\n- Alice's rent is 800 euro a month\n- Alice's cat is called Pepper\n"
	after := "# Alice\n\nAlice lives in the old flat.\n\n- Alice's rent is 900 euro a month\n- Alice's cat is called Pepper\n- Alice's cat is called Pepper\n- The flat has 3 rooms and a balcony\n"
	if got := AddedFacts(before, after, 5); !slices.Equal(got, []string{"Alice's rent is 900 euro a month", "The flat has 3 rooms and a balcony"}) {
		t.Fatalf("added: %q", got)
	}
	if got := AddedFacts(before, after, 1); len(got) != 1 {
		t.Fatalf("max: %q", got)
	}
	if got := StayingFacts(before, after); !slices.Equal(got, []string{"Alice lives in the old flat.", "Alice's cat is called Pepper"}) {
		t.Fatalf("staying: %q", got)
	}
}

// wordsEmbedder: a line is the bag of its words that hold no digit.
type wordsEmbedder struct{ calls int }

func (*wordsEmbedder) Model() string { return "words" }
func (e *wordsEmbedder) Embed(_ context.Context, in []string) ([][]float32, error) {
	e.calls++
	vocab := map[string]int{}
	out := make([][]float32, len(in))
	for i, t := range in {
		out[i] = make([]float32, 128)
		for _, w := range strings.Fields(strings.ToLower(t)) {
			if strings.ContainsAny(w, "0123456789") {
				continue
			}
			if _, ok := vocab[w]; !ok {
				vocab[w] = len(w)*7 + int(w[0])
			}
			out[i][vocab[w]%128]++
		}
	}
	return out, nil
}

func TestSaidPairsKeepsTheStrongestThreeOnce(t *testing.T) {
	held := []SaidLine{
		{"a.md", "Alice's rent is 800 euro a month"},
		{"b.md", "Alice's rent is 800 euro a month flat"},
		{"c.md", "Alice's rent is 810 euro a month for the flat in town"},
		{"d.md", "Alice's rent is 820 euro a month in the flat"},
		{"e.md", "Bob walks to the office every day"},
		{"f.md", "Alice's rent is 900 euro a month"},
	}
	e := &wordsEmbedder{}
	got, err := SaidPairs(context.Background(), e, []string{"Alice's rent is 900 euro a month"}, held)
	if err != nil || e.calls != 1 {
		t.Fatal(err, e.calls)
	}
	// f.md is the same line (no number differs), e.md is another subject, the rest are cut to three, strongest first
	if len(got) != 3 || got[0].Path != "a.md" {
		t.Fatalf("%+v", got)
	}
	for _, g := range got {
		if g.Path == "e.md" || g.Path == "f.md" {
			t.Fatalf("%+v", got)
		}
	}
	if got, _ := SaidPairs(context.Background(), e, nil, held); got != nil {
		t.Fatal(got)
	}
}
