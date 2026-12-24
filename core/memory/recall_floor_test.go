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

// A fact is asked for in other forms than it was written in: with whole words alone, a dessert with nuts was proposed to
// somebody whose allergy was in the memory (2026-12-24).
func TestRecallFindsAFactByAnotherFormOfItsWords(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "persone/marta.md", pageOf("Marta", "Marta è allergica alle noci."))
	write(t, s, "note/alice.md", pageOf("Hazelnut allergy", "Alice gets hives from hazelnuts."))
	write(t, s, "note/posta.md", pageOf("Clients", "Preference: in mails to clients, no exclamation marks."))
	write(t, s, "note/orto.md", pageOf("Orto", "I pomodori vanno legati a giugno."))
	for q, want := range map[string]string{
		"allergie": "persone/marta.md", "allergia": "persone/marta.md", "noce": "persone/marta.md", "cena sabato: allergie degli ospiti": "persone/marta.md",
		"allergies": "note/alice.md", "dessert, baking, food preferences, allergies, diet": "note/alice.md", "mail preferences": "note/posta.md",
	} {
		a := recall(t, s, ix, q, RecallOptions{})
		if pageIn(a, want) == nil || silent(a) {
			t.Errorf("%q: %v %v, want %s", q, shown(a), a.Notes, want)
		}
	}
	for _, q := range []string{"nocivo", "corsi di vela"} {
		if a := recall(t, s, ix, q, RecallOptions{}); len(a.Pages) != 0 {
			t.Errorf("%q: %v, want nothing", q, shown(a))
		}
	}
}

// Function words of the memory's own language say nothing of a question: counted, they hid the answer in four languages.
func TestRecallDoesNotCountTheCommonWordsOfItsLanguage(t *testing.T) {
	s, ix := recallStore(t)
	s.Areas = LanguageNamed("Portuguese").Areas
	write(t, s, "x/marta.md", pageOf("1", "A Marta é alérgica a nozes."))
	write(t, s, "x/bob.md", pageOf("2", "O Bob paga a renda no dia dois."))
	if a := recall(t, s, ix, "jantar de sábado: alergias dos convidados", RecallOptions{}); pageIn(a, "x/marta.md") == nil {
		t.Errorf("%v %v", shown(a), a.Notes)
	}
}
