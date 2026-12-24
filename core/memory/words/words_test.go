package words

import "testing"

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
