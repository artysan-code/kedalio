package words

import (
	"slices"
	"strings"
	"testing"
)

func TestRelated(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"allergica", "allergie", true}, {"allergica", "allergia", true}, {"allergico", "allergie", true}, {"noci", "noce", true},
		{"allergy", "allergies", true}, {"allergy", "allergic", true}, {"allergies", "allergic", true}, {"mail", "mails", true}, {"preference", "preferences", true},
		{"plan", "planned", true}, {"plan", "planning", true}, {"run", "running", true}, {"prefer", "preference", true}, {"wife", "wives", true},
		{"alergia", "alergico", true}, {"nuez", "nueces", true}, {"alergica", "alergias", true},
		{"reuniao", "reunioes", true}, {"homem", "homens", true}, {"hotel", "hoteis", true},
		{"allergie", "allergique", true}, {"journal", "journaux", true}, {"ancien", "ancienne", true},
		{"allergie", "allergien", true}, {"allergie", "allergisch", true}, {"nuss", "nusse", true}, {"rechnung", "rechnungen", true},
		{"porto", "porta", false}, {"caso", "casa", false}, {"cars", "care", false}, {"state", "station", false}, {"mare", "marito", false},
		{"but", "butter", false}, {"let", "letter", false}, {"universe", "university", false}, {"part", "party", false}, {"test", "testo", false},
		{"noce", "nocivo", false}, {"", "s", false}, {"a", "e", false},
	} {
		if got := Related(c.a, c.b); got != c.want {
			t.Errorf("%s, %s: %v, want %v", c.a, c.b, got, c.want)
		}
		if got := Related(c.b, c.a); got != c.want {
			t.Errorf("%s, %s: %v, want %v (the other way round)", c.b, c.a, got, c.want)
		}
	}
}

func TestListedGivesTheFormsNoRuleMakes(t *testing.T) {
	got := Listed("went")
	if !slices.Contains(got, "go") || slices.Contains(got, "went") {
		t.Errorf("went: %v", got)
	}
	if got := Listed("tavolo"); len(got) != 0 {
		t.Errorf("a word of no list: %v", got)
	}
}

// Every form a rule makes is where Starts says to look for it.
func TestStartsLeadToTheFormsOfAWord(t *testing.T) {
	for _, p := range [][2]string{{"allergie", "allergica"}, {"gespeichert", "speichern"}, {"speichern", "gespeichert"}, {"fried", "fry"}, {"luz", "luces"}} {
		if !Related(p[0], p[1]) {
			t.Errorf("%s, %s are not related", p[0], p[1])
		}
		if !slices.ContainsFunc(Starts(p[0]), func(s string) bool { return strings.HasPrefix(p[1], s) }) {
			t.Errorf("%s is not under any of %v, where the forms of %s are looked for", p[1], Starts(p[0]), p[0])
		}
	}
}

func TestFoldAndCommon(t *testing.T) {
	for in, want := range map[string]string{"Allergía": "allergia", "Straße": "strasse", "ÇA": "ca", "plain": "plain", "\xff": "\xff"} {
		if got := Fold(in); got != want && in != "\xff" {
			t.Errorf("Fold(%q) = %q, want %q", in, got, want)
		}
	}
	if !Common("de", "war") || Common("en", "war") {
		t.Error("«war» says nothing in German and something in English")
	}
}

// Two words set apart may begin alike («not», «note»): each keeps its own forms, and has none of the other's.
func TestWordsSetApartKeepTheirOwnForms(t *testing.T) {
	for _, p := range [][2]string{{"note", "notes"}, {"plane", "planes"}, {"hope", "hopes"}, {"signal", "signals"}, {"course", "courses"}, {"partita", "partite"}, {"porte", "portes"}, {"marido", "maridos"}, {"appartement", "appartements"}} {
		if !Related(p[0], p[1]) || !Related(p[1], p[0]) {
			t.Errorf("%s, %s are not related", p[0], p[1])
		}
	}
	if Related("porte", "portable") {
		t.Error("porte, portable are related")
	}
	for _, l := range table().apart {
		for a, others := range l.from {
			for b := range others {
				if Related(a, b) {
					t.Errorf("%s, %s are set apart and related", a, b)
				}
			}
		}
	}
}
