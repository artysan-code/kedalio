package memory

import (
	"context"
	"fmt"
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
type wordsEmbedder struct{ calls, texts, widest int }

func (*wordsEmbedder) Model() string { return "words" }
func (e *wordsEmbedder) Embed(_ context.Context, in []string) ([][]float32, error) {
	e.calls++
	e.texts += len(in)
	e.widest = max(e.widest, len(in))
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
	if err != nil || e.calls != 2 || e.widest > saidChunk {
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

// The same value written another way is no difference; a real one is. When in doubt: no difference.
func TestDiffersInNumberReadsTheSameValueWrittenTwoWays(t *testing.T) {
	same := [][2]string{
		{"The visit is on 12/10/2026 at the clinic", "The visit is on 2026-10-12 at the clinic"},
		{"The visit is on 12 October 2026 at the clinic", "The visit is on 2026-10-12 at the clinic"},
		{"The visit is on 12 ottobre 2026 at the clinic", "The visit is on 12/10/2026 at the clinic"},
		{"The visit is on October 12, 2026 at the clinic", "The visit is on 12 October 2026 at the clinic"},
		{"The visit is on 12/10/2026 at the clinic", "The visit is on 10/12/2026 at the clinic"}, // ambiguous
		{"The visit is on 12/10 at the clinic", "The visit is on 12 October at the clinic"},
		{"The price is 1.000 euro a year", "The price is 1000 euro a year"},
		{"The price is 1,000 euro a year", "The price is 1000 euro a year"},
		{"The price is 1.250.000 euro in all", "The price is 1,250,000 euro in all"},
		{"The price is 1,5 euro a piece", "The price is 1.5 euro a piece"},
		{"The office opens at 9:30 on weekdays", "The office opens at 9.30 on weekdays"},
		{"The office opens at 9am on weekdays", "The office opens at 9 on weekdays"},
		{"The office opens at 17:00 on weekdays", "The office opens at 5pm on weekdays"},
		{"Alice's rent is 800 euro a month", "Alice's rent is 800€ a month"},
		{"Alice's rent is 800 euro a month", "Alice's rent is €800 a month"},
		{"Alice is on the 2nd floor of the building", "Alice is on the 2 floor of the building"},
		{"Alice's rent is 800 euro (2026-11-01) a month", "Alice's rent is 800 euro a month (2026-12-01)"},
		{"The cabin sleeps three people in four rooms", "The cabin sleeps 3 people in four rooms"},
		{"Il rifugio ospita sette persone in quattro stanze", "Il rifugio ospita 7 persone in quattro stanze"},
	}
	for _, c := range same {
		if DiffersInNumber(c[0], c[1]) || DiffersInNumber(c[1], c[0]) {
			t.Errorf("no difference expected: %q | %q", c[0], c[1])
		}
	}
	differ := [][2]string{
		{"Alice's rent is 800 euro a month", "Alice's rent is 900 euro a month"},
		{"The price is 1.5 euro a piece", "The price is 15 euro a piece"},
		{"The visit is on 12/10 at the clinic", "The visit is on 13/10 at the clinic"},
		{"The visit is on 12/10/2026 at the clinic", "The visit is on 12/10/2027 at the clinic"},
		{"The tool is at v1.9 for now", "The tool is at v1.10 for now"},
		{"The office opens at 9:30 on weekdays", "The office opens at 10:30 on weekdays"},
		{"The cabin sleeps three people in the loft", "The cabin sleeps 4 people in the loft"},
		{"The visit is on 12 October 2026 at the clinic", "The visit is on 13 October 2026 at the clinic"},
		{"The price is 1.000 euro a year", "The price is 2.000 euro a year"},
	}
	for _, c := range differ {
		if !DiffersInNumber(c[0], c[1]) {
			t.Errorf("a difference expected: %q | %q", c[0], c[1])
		}
	}
}

// The held lines come in the order of interest and are cut there, not by length: a short line of the page itself stays,
// and one write embeds a bounded number of lines, a few to a request.
func TestSaidPairsBoundsTheLinesAndKeepsTheOrder(t *testing.T) {
	held := []SaidLine{{"a.md", "Rent is 800 euro"}}
	for i := 0; i < 40; i++ {
		held = append(held, SaidLine{"b.md", "A very long line about the neighbours and what they do every day of the week and more"})
	}
	e := &wordsEmbedder{}
	got, err := SaidPairs(context.Background(), e, []string{"Rent is 900 euro"}, held)
	if err != nil || len(got) != 1 || got[0].Path != "a.md" {
		t.Fatalf("%+v %v", got, err)
	}
	if e.texts > saidTexts || e.widest > saidChunk {
		t.Fatalf("%d texts, %d to a request", e.texts, e.widest)
	}
}

// The model is asked only about lines that could be reported: one with no other number never can, and of the rest the
// ones that share words come first. A slow model answers a handful of lines in the time a write may take, not twenty.
func TestSaidPairsAsksTheModelOnlyAboutLinesThatCouldBeReported(t *testing.T) {
	var held []SaidLine
	for i := 0; i < 30; i++ {
		held = append(held,
			SaidLine{"a.md", "Bob walks to the office every day"},
			SaidLine{"a.md", fmt.Sprintf("The garden has %d roses", i+2)})
	}
	held = append(held, SaidLine{"b.md", "Alice's rent is 800 euro a month"})
	e := &wordsEmbedder{}
	got, err := SaidPairs(context.Background(), e, []string{"Alice's rent is 900 euro a month"}, held)
	if err != nil || len(got) != 1 || got[0].Path != "b.md" {
		t.Fatalf("%+v %v", got, err)
	}
	if e.texts > 2 {
		t.Errorf("%d texts for one line that could be reported", e.texts)
	}
	e = &wordsEmbedder{}
	if got, err := SaidPairs(context.Background(), e, []string{"Alice likes tea in the morning"}, held); err != nil || got != nil || e.calls != 0 {
		t.Errorf("a line with no number: %+v %v, %d calls", got, err, e.calls)
	}
}
