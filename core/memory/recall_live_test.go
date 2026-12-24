package memory

import (
	"slices"
	"testing"
)

// The live page of the project a question names comes before its archive and the general know-how.

func workshopMemory(t *testing.T) (*Store, func(q string, w ...RecallWeights) []string) {
	t.Helper()
	s, ix := recallStore(t)
	write(t, s, "progetti/bottega.md", pageOf("Bottega", "La bottega di Alice.\n\n[[progetti/bottega/avvisi]] [[progetti/bottega/archivio/avvisi]]"))
	write(t, s, "progetti/bottega/avvisi.md", pageOf("Avvisi", "La pagina avvisi mostra tre avvisi al giorno, decisi con Bob."))
	write(t, s, "progetti/bottega/archivio/avvisi.md", pageOf("Avvisi della bottega, decisioni",
		"Avvisi della bottega: decisione sugli avvisi, decisione sulla pagina avvisi, decisione sugli avvisi al giorno."))
	write(t, s, "competenze/avvisi.md", pageOf("Come si decide una pagina avvisi",
		"Una pagina avvisi: decisione sugli avvisi, quanti avvisi al giorno, decisione sulla pagina avvisi."))
	return s, func(q string, w ...RecallWeights) []string {
		opts := RecallOptions{}
		if len(w) > 0 {
			opts.Weights = &w[0]
		}
		return shown(recall(t, s, ix, q, opts))
	}
}

func before(t *testing.T, got []string, a, b string) {
	t.Helper()
	i, j := slices.Index(got, a), slices.Index(got, b)
	if i < 0 || (j >= 0 && j < i) {
		t.Errorf("%s does not come before %s: %v", a, b, got)
	}
}

func TestRecallTheLivePageOfTheNamedProjectComesBeforeItsArchiveAndTheKnowHow(t *testing.T) {
	_, ask := workshopMemory(t)
	got := ask("decisione sulla pagina avvisi della bottega")
	for _, p := range []string{"progetti/bottega/archivio/avvisi.md", "competenze/avvisi.md"} {
		before(t, got, "progetti/bottega/avvisi.md", p)
	}
}

func TestRecallWithNoProjectNamedTheKnowHowStillLeads(t *testing.T) {
	_, ask := workshopMemory(t)
	if got := ask("come si decide quanti avvisi mettere in una pagina"); len(got) == 0 || got[0] != "competenze/avvisi.md" {
		t.Errorf("a general question: %v", got)
	}
}

func TestRecallAQuestionThatLooksBackOrNamesTheArchiveIsNotKeptFromIt(t *testing.T) {
	_, ask := workshopMemory(t)
	even := DefaultRecallWeights
	even.ArchiveShare = 1
	for _, q := range []string{"decisione sulla pagina avvisi della bottega nell'archivio", "com'era prima la pagina avvisi della bottega, decisione"} {
		if got, want := ask(q), ask(q, even); !slices.Equal(got, want) {
			t.Errorf("%q: the archive is held back: %v, want %v", q, got, want)
		}
	}
}

func TestRecallWhatOnlyTheArchiveHoldsKeepsItsPlaceAndItsWords(t *testing.T) {
	s, ask := workshopMemory(t)
	write(t, s, "progetti/bottega/archivio/insegna.md", pageOf("Insegna", "L'insegna al neon costava 900 euro."))
	q := "quanto costava l'insegna al neon della bottega"
	even := DefaultRecallWeights
	even.ArchiveShare = 1
	got := ask(q)
	if !slices.Equal(got, ask(q, even)) || slices.Index(got, "progetti/bottega/archivio/insegna.md") > 1 {
		t.Errorf("only the archive holds it: %v, with no share for the archive %v", got, ask(q, even))
	}
}

func TestIsArchivedReadsTheFoldersOfAPath(t *testing.T) {
	for path, want := range map[string]bool{
		"progetti/bottega/avvisi.md":               false,
		"progetti/bottega/archivio/avvisi.md":      true,
		"progetti/archivio/bottega.md":             true,
		"projects/shop/archive/2025/notices.md":    true,
		"progetti/bottega/storia/avvisi.md":        false,
		"progetti/bottega/archivio-fotografico.md": false,
		"progetti/archivio.md":                     false,
	} {
		if got := isArchived(path); got != want {
			t.Errorf("%s: archived %v, want %v", path, got, want)
		}
	}
}

func TestRecallAnArchivedPageGivesWayToItsOwnProjectNotToAPageOfTheSameNameElsewhere(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "progetti/bottega/archivio/note.md", pageOf("Note della bottega", "La vernice della porta era verde salvia."))
	write(t, s, "progetti/serra/note.md", pageOf("Note della serra", "La vernice della porta della serra."))
	q := "vernice della porta"
	even := DefaultRecallWeights
	even.ArchiveShare = 1
	if got, want := shown(recall(t, s, ix, q, RecallOptions{})), shown(recall(t, s, ix, q, RecallOptions{Weights: &even})); !slices.Equal(got, want) {
		t.Errorf("held back for a page of another project: %v, want %v", got, want)
	}
	write(t, s, "progetti/bottega/note.md", pageOf("Note della bottega", "La vernice della porta."))
	before(t, shown(recall(t, s, ix, q, RecallOptions{})), "progetti/bottega/note.md", "progetti/bottega/archivio/note.md")
}

func TestReplacesByNameOnlyInTheProjectTheArchiveBelongsTo(t *testing.T) {
	for _, c := range []struct {
		old, live string
		want      bool
	}{
		{"progetti/bottega/archivio/note.md", "progetti/bottega/note.md", true},
		{"progetti/bottega/archivio/2025/note.md", "progetti/bottega/vendite/note.md", true},
		{"progetti/bottega/archivio/note.md", "progetti/serra/note.md", false},
		{"progetti/bottega/archivio/note.md", "progetti/bottega/altre-note.md", false},
		{"archivio/note.md", "progetti/serra/note.md", false},
	} {
		if got := replacesByName(c.old, c.live); got != c.want {
			t.Errorf("%s by %s: %v, want %v", c.old, c.live, got, c.want)
		}
	}
}
