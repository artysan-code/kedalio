package memory

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// maxSlugBytes keeps a path segment under the 255 bytes a file name may have on Linux and macOS (the export writes one file
// per page); the memory's own limit counts the whole path.
const maxSlugBytes = 200

// slugScripts are the scripts a slug keeps as they are: the letter scripts whose titles the slug used to drop to nothing.
// An explicit list, not "anything but Latin": µ, ², ½, fullwidth digits and ʻokina are no letter of these scripts and keep
// the slug they always had.
var slugScripts = []*unicode.RangeTable{
	unicode.Cyrillic, unicode.Greek, unicode.Armenian, unicode.Georgian, unicode.Arabic, unicode.Hebrew,
	unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya, unicode.Tamil, unicode.Telugu,
	unicode.Kannada, unicode.Malayalam, unicode.Sinhala, unicode.Thai, unicode.Lao, unicode.Tibetan, unicode.Myanmar,
	unicode.Khmer, unicode.Ethiopic, unicode.Mongolian, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul,
}

func inSlugScript(r rune) bool { return r >= 0x80 && unicode.In(r, slugScripts...) }

// nonLatinLetter reports whether r is a letter or digit of one of the slugScripts.
func nonLatinLetter(r rune) bool {
	return inSlugScript(r) && (unicode.IsLetter(r) || unicode.IsNumber(r))
}

// keptLetter is a letter the slug keeps: those of the scripts and the Japanese prolonged sound mark, which belongs to no
// script of its own but ends katakana words (ノート).
func keptLetter(r rune) bool { return nonLatinLetter(r) || r == 0x30FC || r == 0xFF70 }

// vowelMark reports the Arabic and Hebrew combining marks (vowel signs, points, cantillation) that are no letter of their
// own: text is written with or without them. Every other script keeps its marks, for there they change the word (की is
// not क, and the virama of नमस्ते joins its consonants).
func vowelMark(r rune) bool {
	return r >= 0x610 && r <= 0x61A || r >= 0x64B && r <= 0x65F || r == 0x670 || r >= 0x6D6 && r <= 0x6ED || r >= 0x591 && r <= 0x5C7
}

// keptMark reports a combining mark of a slug script that the slug keeps.
func keptMark(r rune) bool {
	return inSlugScript(r) && unicode.In(r, unicode.Mn, unicode.Mc) && !vowelMark(r)
}

// HasNonLatin reports whether a text holds a letter of one of the scripts a slug keeps (not Latin).
func HasNonLatin(s string) bool { return strings.IndexFunc(s, scriptLetter) >= 0 }

// scriptLetter is a letter (not a digit) of the slugScripts: only a letter says the title is in that script, so "x٣" keeps
// the slug it had.
func scriptLetter(r rune) bool { return inSlugScript(r) && unicode.IsLetter(r) }

// greekFold drops the tonos and the dialytika, which capitals are written without, and the final sigma, which lower
// casing leaves apart from σ: ΑΘΗΝΑ, Αθήνα and αθηνα are one name.
var greekFold = strings.NewReplacer(
	"ά", "α", "έ", "ε", "ή", "η", "ί", "ι", "ό", "ο", "ύ", "υ", "ώ", "ω", "ϊ", "ι", "ΐ", "ι", "ϋ", "υ", "ΰ", "υ", "ς", "σ",
)

// NonLatinSlug is a path segment made from a title with a letter or digit in one of the slugScripts, and false for a
// title without one (which keeps the slug it always had). Letters and digits stay as they are, lower cased where the script has
// case, in NFC; anything else is one dash; the Arabic vowel signs and Hebrew points are dropped, the marks of every other
// script kept. Latin letters outside the accent table are what they were: a dash.
//
// A word that mixes Latin and Cyrillic look-alikes (a Latin "a" in a Russian word) gives a slug of its own: it is not
// folded to one script. The memory is one person's, who types it in one layout, so a collision made by homoglyphs is not
// worth the table it would need.
func NonLatinSlug(seg string) (string, bool) {
	if !HasNonLatin(seg) {
		return "", false
	}
	// NFC first, complete: a Mac's file names (NFD) and a keyboard's text give one path
	folded := greekFold.Replace(Fold(norm.NFC.String(seg)))
	var b strings.Builder
	dash := false
	for _, r := range folded {
		switch {
		case r < 0x80 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_'):
			b.WriteRune(r)
			dash = false
		case keptLetter(r) || keptMark(r):
			b.WriteRune(r)
			dash = false
		case vowelMark(r) || unicode.In(r, unicode.Mn, unicode.Me):
			// a mark with no letter of its own: nothing, not a separator
		case !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > maxSlugBytes {
		cut := maxSlugBytes
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = strings.Trim(out[:cut], "-")
	}
	return out, true
}
