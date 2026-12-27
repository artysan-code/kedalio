package memory

import (
	"fmt"
	"slices"
	"testing"
)

// The memory says «nothing relevant» when it holds nothing about the question, and only then.

func silent(a RecallAnswer) bool { return slices.Contains(a.Notes, "nothing relevant") }

// garden is a memory where «piano» and «casa» are on every page and say nothing of a question.
func garden(t *testing.T) (*Store, func(q string) RecallAnswer) {
	t.Helper()
	s, ix := recallStore(t)
	for i := range 12 {
		write(t, s, fmt.Sprintf("progetti/piano-%d.md", i), pageOf(fmt.Sprintf("Piano lavori %d", i),
			fmt.Sprintf("Il piano della casa numero %d, con le cose da fare e chi le fa.\n\nTutto il resto nella casa va avanti come sempre.", i)))
	}
	write(t, s, "note/caldaia.md", pageOf("Caldaia", "La caldaia ha la pressione a 1,2 bar.\n\nIl tecnico si chiama Bruno e passa a novembre."))
	return s, func(q string) RecallAnswer { return recall(t, s, ix, q, RecallOptions{}) }
}

func TestRecallACommonWordInATitleIsNoAnswer(t *testing.T) {
	_, ask := garden(t)
	if a := ask("qual è il piano migliore per cucinare la carbonara con guanciale e pecorino in casa"); !silent(a) || len(a.Pages) != 0 {
		t.Errorf("only words every page holds were found, want nothing relevant: %v %v", shown(a), a.Notes)
	}
}

func TestRecallALongQuestionSaidInOtherWordsStillFindsItsPageByTheRareOneItHolds(t *testing.T) {
	_, ask := garden(t)
	// one word of seven is on the page, and it is the one that matters
	a := ask("mi ricordi quanto deve segnare il manometro della caldaia quando funziona bene")
	if silent(a) || len(a.Pages) == 0 || a.Pages[0].Path != "note/caldaia.md" {
		t.Errorf("the page was hidden behind nothing relevant: %v %v", shown(a), a.Notes)
	}
}

func TestNothingHereWeighsTheNearnessWithTheRareWordsAPageHolds(t *testing.T) {
	w := DefaultRecallWeights
	near := 0.70
	for name, c := range map[string]struct {
		cosine, share float64
		want          bool
	}{
		"far in both":                     {0.45, 0.15, true},
		"near in meaning":                 {0.62, 0, false},
		"not so near, but the words hold": {0.50, 0.60, false},
		"a little of each":                {0.52, 0.10, true},
	} {
		if got := w.farFrom(c.cosine, c.share, near); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	w.FloorMeaning = near
	if w.farFrom(0.1, 0, near) {
		t.Error("a margin as wide as the threshold is no floor")
	}
}

// Function words of the memory's own language say nothing of a question: counted, they hid the answer in four languages.
func TestRecallDoesNotCountTheCommonWordsOfItsLanguage(t *testing.T) {
	s, ix := recallStore(t)
	s.Areas = LanguageNamed("Portuguese").Areas
	write(t, s, "x/marta.md", pageOf("1", "A Marta é alérgica a nozes."))
	write(t, s, "x/bob.md", pageOf("2", "O Bob paga a renda no dia dois."))
	if a := recall(t, s, ix, "quem é que não pode ou não deve comer muito mais nozes no jantar", RecallOptions{}); pageIn(a, "x/marta.md") == nil {
		t.Errorf("%v %v", shown(a), a.Notes)
	}
}
