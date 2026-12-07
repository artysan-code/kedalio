package memory

import (
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestNonLatinSlugComposesWhatAMacAndAKeyboardSpellApart(t *testing.T) {
	for in, want := range map[string]string{
		"한국":      "한국", // Hangul as jamo (a Mac's file name) = the syllables
		"й ё":     "й-ё",
		"άς":      "ασ",   // tonos dropped, final sigma folded
		"שָׁלוֹם": "שלום", // Hebrew points dropped, not a separator
	} {
		if got, ok := NonLatinSlug(in); !ok || got != want {
			t.Errorf("NonLatinSlug(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := NonLatinSlug("Città Nuova"); ok {
		t.Error("a Latin title is not for NonLatinSlug")
	}
}

// slugSamples are titles in several scripts, with and without marks.
var slugSamples = []string{
	"한국", "Привет мир", "Йёжик й", "Αθήνα ΆΣ", "שָׁלוֹם", "مَرْحَبًا", "नमस्ते दुनिया", "की", "का", "বাংলা", "தமிழ்", "สวัสดี ครับ",
	"日本語のがぎ ぱ", "ガギ パ", "漢字", "Заметка Project", "Ողջույն", "გამარჯობა", "ก็ กั้น", "ǵ й ё ї ў ѓ ќ",
}

func TestNonLatinSlugIsOneWhateverTheNormalization(t *testing.T) {
	for _, in := range slugSamples {
		a, ok := NonLatinSlug(in)
		if !ok || a == "" {
			t.Errorf("NonLatinSlug(%q) = %q, %v", in, a, ok)
		}
		if b, _ := NonLatinSlug(norm.NFD.String(in)); a != b {
			t.Errorf("NFC %q and NFD %q give %q and %q", in, norm.NFD.String(in), a, b)
		}
	}
}

func TestNonLatinSlugKeepsTheMarksThatChangeAWord(t *testing.T) {
	words := []string{"की", "क", "का", "कि", "नमस्ते", "नमसते", "คน", "ค้น", "ก็", "ก", "বাংলা", "বাংল", "தமிழ்", "தமிழ"}
	seen := map[string]string{}
	for _, w := range words {
		got, ok := NonLatinSlug(w)
		if !ok {
			t.Fatalf("NonLatinSlug(%q) is not a slug", w)
		}
		if other, dup := seen[got]; dup {
			t.Errorf("%q and %q give one slug %q", other, w, got)
		}
		seen[got] = w
	}
	if got, _ := NonLatinSlug("नमस्ते"); !strings.ContainsRune(got, 0x94D) {
		t.Errorf("the virama of नमस्ते is gone: %q", got)
	}
}

// What a title that is only Latin-ish (a symbol, a digit form, a modifier letter) gave before, it still gives.
func TestNonLatinSlugLeavesLatinishTitlesAlone(t *testing.T) {
	for _, in := range []string{
		"µ", "µm 5", "m²", "½ cup", "２０２６", "Ａｂｃ", "ʻokina", "Hawaiʻi", "x³", "№ 5", "ª º", "ǅ", "ℓ", "Ⅻ", "Ä Ö ß", "ﬁne", "①", "x٣", "v๓", "2026 ٢٠٢٦",
		"naïve café", "Città Nuova",
	} {
		if got, ok := NonLatinSlug(in); ok {
			t.Errorf("NonLatinSlug(%q) = %q: a title with no letter of the listed scripts keeps the old slug", in, got)
		}
	}
}
