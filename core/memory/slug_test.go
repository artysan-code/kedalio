package memory

import "testing"

func TestNonLatinSlugComposesWhatAMacAndAKeyboardSpellApart(t *testing.T) {
	for in, want := range map[string]string{
		"한국":  "한국", // Hangul as jamo (a Mac's file name) = the syllables
		"й ё":   "й-ё",
		"άς":     "ασ",   // tonos dropped, final sigma folded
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
