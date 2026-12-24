package memory

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"kedalio/core/memory/search"
)

// The pack shows the words that answer, not only the page that holds them.

func pageIn(a RecallAnswer, path string) *RecallPage {
	i := slices.IndexFunc(a.Pages, func(p RecallPage) bool { return p.Path == path })
	if i < 0 {
		return nil
	}
	return &a.Pages[i]
}

func filler(word string, lines int) string {
	var b strings.Builder
	for i := range lines {
		fmt.Fprintf(&b, "- %s: riga numero %d che riempie la pagina di cose di ogni giorno.\n", word, i)
	}
	return b.String()
}

func TestRecallALongPageShowsThePassageThatAnswersNotOnlyItsOpening(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "progetti/serra.md", pageOf("Serra",
		"La serra di Alice.\n\n## Lavori\n\n"+filler("lavori", 60)+"\n## Irrigazione\n\nLa pompa parte alle 6:40 con il timer blu.\n\n## Altro\n\n"+filler("altro", 60)))
	a := recall(t, s, ix, "a che ora parte la pompa della serra", RecallOptions{})
	p := pageIn(a, "progetti/serra.md")
	if p == nil {
		t.Fatalf("the page did not come back: %v", shown(a))
	}
	if !strings.Contains(p.Body, "alle 6:40 con il timer blu") {
		t.Errorf("the answer is not in the text:\n%s", p.Body)
	}
	if !strings.HasPrefix(p.Body, "# Serra") || !strings.Contains(p.Body, gap) || !p.Cut {
		t.Errorf("want the opening, the gap mark and cut (%v):\n%s", p.Cut, p.Body)
	}
	if sent, _ := json.Marshal(p.Body); len(sent)-2 > PageCharsMost {
		t.Errorf("%d characters as sent, the connector cuts at %d", len(sent)-2, PageCharsMost)
	}
}

func TestRecallAPagePastTheOnesInFullBringsThePassageTheSearchFound(t *testing.T) {
	s, ix := recallStore(t)
	for i := range 3 {
		write(t, s, fmt.Sprintf("progetti/vivaio-%d.md", i), pageOf(fmt.Sprintf("Vivaio consegne %d", i),
			"Vivaio, consegne e furgone.\n\n"+filler("vivaio consegne furgone", 25)))
	}
	write(t, s, "note/targhe.md", pageOf("Targhe", "Appunti sparsi.\n\n## Mezzi\n\nIl furgone delle consegne del vivaio ha la targa EX123MP."))
	a := recall(t, s, ix, "vivaio consegne furgone", RecallOptions{})
	p := pageIn(a, "note/targhe.md")
	if p == nil {
		t.Fatalf("the page came without its text: %v", shown(a))
	}
	if !strings.Contains(p.Body, "targa EX123MP") {
		t.Errorf("the passage found is not in the text:\n%s", p.Body)
	}
	if a.Tokens > 2000 {
		t.Errorf("%d tokens over a budget of 2000", a.Tokens)
	}
	off := DefaultRecallWeights
	off.PassageMax = 0
	if got := pageIn(recall(t, s, ix, "vivaio consegne furgone", RecallOptions{Weights: &off}), "note/targhe.md"); got != nil {
		t.Errorf("PassageMax 0 still shows a passage: %q", got.Body)
	}
}

func TestExcerptIsTheWholePageWhenItFitsAndRepeatsNothingOfItsOpening(t *testing.T) {
	short := pageOf("Orto", "Le rose vanno potate a febbraio.")
	if got, cut := excerpt(short, search.Citation{}, nil, nil, 1500); got != short || cut {
		t.Errorf("a page that fits: %q, cut %v", got, cut)
	}
	long := pageOf("Orto", "Le rose vanno potate a febbraio.\n\n"+filler("orto", 80))
	got, cut := excerpt(long, search.Citation{Text: "Le rose vanno potate a febbraio."}, []string{"rose"}, nil, 1500)
	if !cut || strings.Count(got, "potate a febbraio") != 1 || strings.Contains(got, gap) {
		t.Errorf("a passage the opening already holds is said once, with no gap: cut %v\n%s", cut, got)
	}
}

func TestExcerptHoldsItsLengthAsSentWhateverTheTextIsMadeOf(t *testing.T) {
	// a quote, a newline and an accent take more room as sent than they do on the page
	noisy := pageOf("Tabella", strings.Repeat("| \"è\" | <b> |\n", 400)+"\n## Prezzi\n\nIl vaso grande costa 14 euro.")
	got, _ := excerpt(noisy, search.Citation{Heading: "Prezzi", Text: "## Prezzi\n\nIl vaso grande costa 14 euro."}, []string{"vaso"}, nil, 1500)
	if sent, _ := json.Marshal(got); len(sent)-2 > 1500 {
		t.Errorf("%d characters as sent, want at most 1500", len(sent)-2)
	}
	if !strings.Contains(got, "costa 14 euro") {
		t.Errorf("the passage was cut away:\n%s", got[max(0, len(got)-200):])
	}
}

func TestWindowIsThePartOfAPassageThatHoldsMostOfTheQuestionsWords(t *testing.T) {
	text := "Prima frase che parla del tempo. " + strings.Repeat("Una frase qualunque sul giardino. ", 20) +
		"La chiave della serra sta sotto il vaso rosso. " + strings.Repeat("Altra frase di contorno. ", 20)
	got := window(text, []string{"chiave", "serra"}, nil, 200)
	if !strings.Contains(got, "sotto il vaso rosso") || len([]rune(got)) > 200 {
		t.Errorf("window = %q (%d characters)", got, len([]rune(got)))
	}
	if got := window(text, nil, nil, 100); !strings.HasPrefix(got, "Prima frase") {
		t.Errorf("with no word to look for it opens at the start, got %q", got)
	}
	if got := window(strings.Repeat("parola ", 100), []string{"parola"}, nil, 50); len([]rune(got)) > 50 || got == "" {
		t.Errorf("one long sentence is cut at a word: %q", got)
	}
}

func TestRecallTheBudgetCountsTheRelatedLinesAsTheyAreSent(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "progetti/bottega.md", pageOf("Bottega", "La bottega di Bob.\n\n[[note/n0]] [[note/n1]] [[note/n2]] [[note/n3]] [[note/n4]] [[note/n5]]"))
	for i := range 6 {
		write(t, s, fmt.Sprintf("note/n%d.md", i), pageOf(fmt.Sprintf("Nota %d", i), strings.Repeat("testo lungo di apertura ", 40)))
	}
	// a line is a path and a title: six of them cost well under what is left of 300 tokens
	if a := recall(t, s, ix, "bottega", RecallOptions{Budget: 300}); len(a.Related) != 6 {
		t.Errorf("%d related lines, want 6: %+v", len(a.Related), shown(a))
	}
}

func TestRecallAPageOnlyALinkBroughtOpensWithItsFirstLineWhenThereIsRoom(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "progetti/bottega.md", pageOf("Bottega", "La bottega di Bob, con [[persone/carla]]."))
	write(t, s, "persone/carla.md", pageOf("Carla", "Tiene i conti il giovedì.\n\n"+filler("conti", 20)))
	p := pageIn(recall(t, s, ix, "bottega", RecallOptions{}), "persone/carla.md")
	if p == nil || !p.Near || !p.Cut || p.Body != "Tiene i conti il giovedì." {
		t.Errorf("the page next door = %+v", p)
	}
}

func TestRecallTheCoreStillGivesItsPagesInFull(t *testing.T) {
	s, ix := recallStore(t)
	for i := range 3 {
		write(t, s, fmt.Sprintf("io/profilo-%d.md", i), pageOf(fmt.Sprintf("Profilo %d", i), "Alice preferisce le risposte brevi."))
	}
	full := 0
	for _, p := range recall(t, s, ix, "", RecallOptions{}).Pages {
		if !p.Near {
			full++
		}
	}
	if full != 3 {
		t.Errorf("%d pages in full in the core, want 3", full)
	}
}

func TestRecallAPassageSaysWhereItsPageComesFromAndWhenItWasChecked(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "note/listino.md", pageOf("Listino vasi", "Il listino dei vasi, vasi grandi e vasi piccoli."))
	write(t, s, "note/telefonata.md", "---\norigin: chat of 2026-05-20\nchecked: 2026-06-30\n---\n"+pageOf("Telefonata", "Alice chiede il listino dei vasi, [[note/listino]]."))
	p := pageIn(recall(t, s, ix, "listino vasi", RecallOptions{Now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}), "note/telefonata.md")
	if p == nil || !p.Near || p.Origin != "chat of 2026-05-20" || p.Checked != "2026-06-30" {
		t.Errorf("the passage came without its day: %+v", p)
	}
}

func TestRecallAShortPagePastTheFirstComesWholeALongOneByItsPassage(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "note/vasi.md", pageOf("Vasi", "I vasi della serra, vasi e ancora vasi.\n\n"+filler("vasi", 10)))
	write(t, s, "note/vasi-corti.md", pageOf("Vasi corti", "Dodici vasi corti.\n\nStanno sul ripiano in alto."))
	write(t, s, "note/vasi-lunghi.md", pageOf("Vasi lunghi", "I vasi lunghi.\n\n"+filler("pagina", 30)+"\n## Dove\n\nI vasi lunghi stanno in cantina."))
	a := recall(t, s, ix, "vasi", RecallOptions{})
	if p := pageIn(a, "note/vasi-corti.md"); p == nil || p.Cut || !strings.Contains(p.Body, "ripiano in alto") {
		t.Errorf("the short page = %+v", p)
	}
	if p := pageIn(a, "note/vasi-lunghi.md"); p == nil || !p.Cut || sentLen(p.Body) > 600 {
		t.Errorf("the long page = %+v", p)
	}
}

// inTime fails the test when f does not end: a recall that spins takes a processor from everything else.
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

func TestExcerptEndsAndHoldsItsLengthWhateverThePageIsMadeOf(t *testing.T) {
	line := strings.Repeat("parola ", 400)
	for name, c := range map[string]struct {
		body string
		cite search.Citation
		max  int
	}{
		"a heading as long as a page":       {pageOf("Titolo", line), search.Citation{Heading: strings.Repeat("sezione ", 200), Text: "il testo trovato"}, 1500},
		"signs that take six characters":    {pageOf("Titolo", line), search.Citation{Text: strings.Repeat("<&>", 200)}, 800},
		"one line with no space":            {strings.Repeat("x", 5000), search.Citation{Text: strings.Repeat("y", 3000)}, 1500},
		"bytes that are no text":            {strings.Repeat("\xff\xfe", 3000), search.Citation{Text: "\xff"}, 1500},
		"nothing but white space and marks": {strings.Repeat("\n \n", 2000), search.Citation{}, 1500},
		"no room":                           {pageOf("Titolo", line), search.Citation{Text: "trovato"}, 1},
	} {
		inTime(t, name, func() {
			got, cut := excerpt(c.body, c.cite, []string{"trovato"}, nil, c.max)
			if n := sentLen(got); n > c.max || !cut {
				t.Errorf("%s: %d characters as sent, at most %d; cut %v", name, n, c.max, cut)
			}
		})
	}
}

func TestExcerptOpensALongLineInsteadOfLeavingTheHeadingAlone(t *testing.T) {
	got, _ := excerpt("# Contratto\n\n"+strings.Repeat("Una clausola dopo l'altra, tutta su una riga. ", 45), search.Citation{}, nil, nil, 1500)
	if n := sentLen(got); n < 1200 || !strings.HasPrefix(got, "# Contratto\n\nUna clausola") {
		t.Errorf("%d characters of the 1500 there is room for: %.80q", n, got)
	}
}

// A page grows at its end: the fact that replaced another is often past the cut, and the old one alone reads as the answer.
func TestRecallACutPageShowsALaterLineThatSaysAsMuch(t *testing.T) {
	s, ix := recallStore(t)
	notes := func(from, to int) string {
		var b strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&b, "- Something else of the shop, number %d, that nobody asks about here.\n", i)
		}
		return b.String()
	}
	write(t, s, "work/shop.md", pageOf("Shop", notes(0, 3)+"- The production server is in Frankfurt.\n"+notes(3, 40)+"- The production server moved to Milan.\n"+notes(40, 43)))
	a := recall(t, s, ix, "which city is the production server in", RecallOptions{Budget: 700})
	if len(a.Pages) == 0 || !a.Pages[0].Cut {
		t.Fatalf("the page is not cut: %v", shown(a))
	}
	for _, want := range []string{"in Frankfurt", "moved to Milan"} {
		if !strings.Contains(a.Pages[0].Body, want) {
			t.Errorf("%q is not in the excerpt:\n%s", want, a.Pages[0].Body)
		}
	}
	terms := []string{"production", "server"}
	page := "# Shop\n\nThe production server is in Frankfurt.\n" + notes(0, 12) + "\n## Discarded\n\n- A production server in Milan.\n" + notes(12, 40)
	if got, _ := excerpt(page, search.Citation{}, terms, nil, 700); !strings.HasSuffix(got, "## Discarded\n\n- A production server in Milan.") {
		t.Errorf("the line is without the heading that says what it is:\n%s", got)
	}
	// what leaves the opening for the line may be the answer: with a word of the question in it, it stays
	page = strings.Replace(page, "number 8, that", "number 8 on the server, that", 1)
	if got, _ := excerpt(page, search.Citation{}, terms, nil, 700); strings.Contains(got, "Milan") || !strings.Contains(got, "number 8 on the server") {
		t.Errorf("the end of the opening gave way:\n%s", got)
	}
	// the opening may end inside a line, whose rest is no line of its own
	if got := laterLine("- The production", " server of the production.\n- Nothing.\n", terms, nil, 200); got != "" {
		t.Errorf("the rest of a line shown: %q", got)
	}
	// a line that says less of the question than the one shown takes no room from the opening
	if got := laterLine("- The production server is in Frankfurt.", "- A server.\n- Production of milk.\n", terms, nil, 200); got != "" {
		t.Errorf("%q", got)
	}
}

func TestAWordIsContentAsItIsWritten(t *testing.T) {
	s, _ := recallStore(t)
	if got := s.content(contentTerms("quale tè preferisce Marta")); !slices.Contains(got, "tè") {
		t.Errorf("tea is gone: %v", got)
	}
	var b strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&b, "word%d ", i)
	}
	if n := len(contentTerms(b.String())); n != questionTerms {
		t.Errorf("%d words of a long text", n)
	}
}

// The room the pages after it leave goes to the page that leads: alone on its subject, it was cut with most of the pack empty.
func TestRecallThePageThatLeadsTakesTheRoomTheOthersLeave(t *testing.T) {
	s, ix := recallStore(t)
	page := pageOf("Serra", "La serra di Alice.\n\n- La pompa della serra parte alle 6.\n"+filler("lavori", 25)+"- Da maggio parte alle 9, il vecchio orario non vale.\n")
	write(t, s, "progetti/serra.md", page)
	ask := func() (*RecallPage, int) {
		a := recall(t, s, ix, "a che ora parte la pompa della serra", RecallOptions{})
		n := 0
		for _, p := range a.Pages {
			n += sentLen(p.Body)
		}
		return pageIn(a, "progetti/serra.md"), n
	}
	p, _ := ask()
	if p == nil || p.Cut || !strings.Contains(p.Body, "Da maggio parte alle 9") {
		t.Fatalf("alone, the page is not whole: %+v", p)
	}
	for i := range 3 {
		write(t, s, fmt.Sprintf("note/pompa-%d.md", i), pageOf(fmt.Sprintf("Pompa %d", i), "La pompa della serra parte da sola. "+strings.Repeat("Altro sulla pompa. ", 22)))
	}
	p, all := ask()
	if p == nil || all > DefaultRecallWeights.PageChars+DefaultRecallWeights.NearChars {
		t.Errorf("with other pages on it the pack is %d characters: %+v", all, p)
	}
}

func TestRecallTheRoomLeftKeepsTheSmallAnswerSmallAndSaysWhatIsMissing(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "progetti/serra.md", pageOf("Serra", "La serra di Alice.\n\n- La pompa della serra parte alle 6.\n"+filler("lavori", 25)+
		"\n## Storia\n\n"+filler("storia", 40)))
	p := pageIn(recall(t, s, ix, "a che ora parte la pompa della serra", RecallOptions{}), "progetti/serra.md")
	if p == nil || !p.Cut || strings.Contains(p.Body, "storia: riga") || sentLen(p.Body) <= pageChars {
		t.Errorf("a page without its history is not said to go on: %+v", p)
	}
	p = pageIn(recall(t, s, ix, "a che ora parte la pompa della serra", RecallOptions{Budget: 700}), "progetti/serra.md")
	if p == nil || sentLen(p.Body) > pageChars {
		t.Errorf("a small budget got a long page: %+v", p)
	}
}
