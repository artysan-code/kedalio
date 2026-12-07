package memory

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxSlugBytes keeps a path segment under the 255 bytes a file name may have on Linux and macOS (the export writes one file
// per page); the memory's own limit counts the whole path.
const maxSlugBytes = 200

// nonLatinLetter reports whether r is a letter or digit of a script that is not Latin: one a slug used to drop.
func nonLatinLetter(r rune) bool {
	return r >= 0x80 && (unicode.IsLetter(r) || unicode.IsNumber(r)) && !unicode.Is(unicode.Latin, r)
}

// HasNonLatin reports whether a text holds a letter or digit of a script other than Latin.
func HasNonLatin(s string) bool { return strings.IndexFunc(s, nonLatinLetter) >= 0 }

// greekFold drops the tonos and the dialytika, which capitals are written without, and the final sigma, which lower
// casing leaves apart from σ: ΑΘΗΝΑ, Αθήνα and αθηνα are one name.
var greekFold = strings.NewReplacer(
	"ά", "α", "έ", "ε", "ή", "η", "ί", "ι", "ό", "ο", "ύ", "υ", "ώ", "ω", "ϊ", "ι", "ΐ", "ι", "ϋ", "υ", "ΰ", "υ", "ς", "σ",
)

// composed is the letters that are written as a base and a combining mark and that are a letter of their own in
// their alphabet (й is not и), so the two spellings, which a Mac and a keyboard make differently, give one slug.
var composed = map[[2]rune]rune{
	{'и', 0x306}: 'й', {'е', 0x308}: 'ё', {'і', 0x308}: 'ї', {'у', 0x306}: 'ў', {'г', 0x301}: 'ѓ', {'к', 0x301}: 'ќ',
}

const voicedKana = "かきくけこさしすせそたちつてとはひふへほカキクケコサシスセソタチツテトハヒフヘホ"

// compose is the NFC composition of the sequences a slug of a non-Latin title meets: the Cyrillic letters above, the
// kana with a dakuten or handakuten, the Hangul jamo. Other marks are dropped by the caller.
func compose(rs []rune) []rune {
	out := make([]rune, 0, len(rs))
	for _, r := range rs {
		if n := len(out); n > 0 {
			prev := out[n-1]
			switch {
			case composed[[2]rune{prev, r}] != 0:
				out[n-1] = composed[[2]rune{prev, r}]
				continue
			case r == 0x3099 && strings.ContainsRune(voicedKana, prev):
				out[n-1] = prev + 1
				continue
			case r == 0x309A && strings.ContainsRune("はひふへほハヒフヘホ", prev):
				out[n-1] = prev + 2
				continue
			case prev >= 0x1100 && prev <= 0x1112 && r >= 0x1161 && r <= 0x1175: // lead + vowel
				out[n-1] = 0xAC00 + ((prev-0x1100)*21+(r-0x1161))*28
				continue
			case prev >= 0xAC00 && prev <= 0xD7A3 && (prev-0xAC00)%28 == 0 && r >= 0x11A8 && r <= 0x11C2: // + trailing
				out[n-1] = prev + (r - 0x11A7)
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// NonLatinSlug is a path segment made from a title with a letter or digit in a script other than Latin, and false for a
// title without one (which keeps the slug it always had). Letters and digits stay as they are, lower cased where the script has
// case, in NFC; anything else is one dash; the combining marks that are no letter of their own (Arabic vowel signs,
// Hebrew points) are dropped. Latin letters outside the accent table are what they were: a dash.
func NonLatinSlug(seg string) (string, bool) {
	if !HasNonLatin(seg) {
		return "", false
	}
	rs := compose([]rune(greekFold.Replace(Fold(seg))))
	var b strings.Builder
	dash := false
	for _, r := range rs {
		switch {
		case r < 0x80 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_'):
			b.WriteRune(r)
			dash = false
		case nonLatinLetter(r):
			b.WriteRune(r)
			dash = false
		case unicode.In(r, unicode.Mn, unicode.Me):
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
