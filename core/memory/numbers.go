package memory

import (
	"regexp"
	"strconv"
	"strings"
)

// The numbers and dates a line states, read so that the same value written two ways is one: 12/10/2026, 2026-10-12 and
// 12 October 2026; 1.000, 1,000 and 1000; 9:30 and 9.30; 800, 800€ and €800; 2nd and 2; three and 3. When a way of
// writing can be read two ways (12/10/2026 is the 12th of October or the 10th of December) both are kept and the lines
// agree if any reading does: when in doubt, no difference.

// DiffersInNumber reports whether a number or a date (a word with a digit) is in one line and not in the other,
// names and codes without a digit left aside, the stamp of the day a line was said left out.
func DiffersInNumber(a, b string) bool {
	ta, tb := numberTokens(a), numberTokens(b)
	return unmatched(ta, tb) || unmatched(tb, ta)
}

// numTok is a value a line states: its readings, and whether it was written with digits (a number written as a word
// only cancels a digit in the other line, it never makes a difference by itself).
type numTok struct {
	alts   []string
	digits bool
}

func unmatched(x, y []numTok) bool {
	for _, tx := range x {
		if !tx.digits {
			continue
		}
		found := false
		for _, ty := range y {
			if agree(tx.alts, ty.alts) {
				found = true
				break
			}
		}
		if !found {
			return true
		}
	}
	return false
}

func agree(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y || sameDay(x, y) {
				return true
			}
		}
	}
	return false
}

// sameDay: two dates "d:YYYY-MM-DD" that are the same day when one has no year (0000).
func sameDay(x, y string) bool {
	if len(x) != 12 || len(y) != 12 || x[:2] != "d:" || y[:2] != "d:" {
		return false
	}
	return x[7:] == y[7:] && (x[2:6] == "0000" || y[2:6] == "0000")
}

const monthNames = `january|february|april|june|july|august|september|october|november|december|jan|feb|apr|jun|jul|aug|sept|sep|oct|nov|dec|` +
	`gennaio|febbraio|marzo|aprile|maggio|giugno|luglio|agosto|settembre|ottobre|novembre|dicembre|gen|giu|lug|ott|dic|march|may`

var (
	months = map[string]int{"jan": 1, "gen": 1, "gennaio": 1, "january": 1, "feb": 2, "febbraio": 2, "february": 2,
		"mar": 3, "march": 3, "marzo": 3, "apr": 4, "april": 4, "aprile": 4, "may": 5, "maggio": 5, "giugno": 6, "giu": 6,
		"jun": 6, "june": 6, "jul": 7, "july": 7, "lug": 7, "luglio": 7, "aug": 8, "august": 8, "agosto": 8, "sep": 9,
		"sept": 9, "september": 9, "settembre": 9, "oct": 10, "ott": 10, "october": 10, "ottobre": 10, "nov": 11,
		"november": 11, "novembre": 11, "dec": 12, "dic": 12, "december": 12, "dicembre": 12}
	numberWords = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8,
		"nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "uno": 1, "due": 2, "tre": 3, "quattro": 4, "cinque": 5,
		"sei": 6, "sette": 7, "otto": 8, "nove": 9, "dieci": 10, "undici": 11, "dodici": 12}

	anyStamp   = regexp.MustCompile(`\s*\((?:\d{4}-\d{2}(?:-\d{2})?|\d{1,2}/\d{1,2}(?:/\d{2,4})?)\)`)
	isoDate    = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)
	slashDate  = regexp.MustCompile(`\b(\d{1,2})[/.-](\d{1,2})[/.-](\d{4}|\d{2})\b`)
	dayMonth   = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th|°|º)?\s+(?:of\s+|di\s+)?(` + monthNames + `)\b\.?(?:,?\s+(\d{4})\b)?`)
	monthDay   = regexp.MustCompile(`(?i)\b(` + monthNames + `)\b\.?\s+(\d{1,2})(?:st|nd|rd|th)?\b(?:,?\s+(\d{4})\b)?`)
	slashShort = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})\b`)
	clock      = regexp.MustCompile(`(?i)\b(\d{1,2})([:.])(\d{2})\s*(am|pm)?\b`)
	hourAmPm   = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(am|pm)\b`)
	plainNum   = regexp.MustCompile(`^([€$£]?)(\d[\d.,]*\d|\d)([a-zA-Z%€$£°º]{0,4})$`)
	thousands  = regexp.MustCompile(`^\d{1,3}(?:[.,]\d{3})+$`)
	decimal    = regexp.MustCompile(`^\d+[.,]\d+$`)
	tokenSplit = regexp.MustCompile(`[\s()«»"]+`)
)

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func dateKey(y, m, d int) string {
	return "d:" + pad(y, 4) + "-" + pad(m, 2) + "-" + pad(d, 2)
}

func pad(n, w int) string {
	s := strconv.Itoa(n)
	return strings.Repeat("0", max(0, w-len(s))) + s
}

func validMD(m, d int) bool { return m >= 1 && m <= 12 && d >= 1 && d <= 31 }

// numberTokens are the values a line states.
func numberTokens(s string) []numTok {
	s = leadStamp.ReplaceAllString(WithoutInferred(s), "")
	s = anyStamp.ReplaceAllString(s, " ")
	var out []numTok
	take := func(re *regexp.Regexp, f func(m []string) []string) {
		s = re.ReplaceAllStringFunc(s, func(whole string) string {
			if alts := f(re.FindStringSubmatch(whole)); len(alts) > 0 {
				out = append(out, numTok{alts, true})
				return " "
			}
			return whole
		})
	}
	take(isoDate, func(m []string) []string {
		if validMD(atoi(m[2]), atoi(m[3])) {
			return []string{dateKey(atoi(m[1]), atoi(m[2]), atoi(m[3]))}
		}
		return nil
	})
	take(slashDate, func(m []string) []string {
		y := atoi(m[3])
		if len(m[3]) == 2 {
			y += 2000
		}
		var alts []string
		if validMD(atoi(m[2]), atoi(m[1])) { // day first
			alts = append(alts, dateKey(y, atoi(m[2]), atoi(m[1])))
		}
		if validMD(atoi(m[1]), atoi(m[2])) { // month first
			alts = append(alts, dateKey(y, atoi(m[1]), atoi(m[2])))
		}
		return alts
	})
	named := func(m []string, mon, day, year string) []string {
		return []string{dateKey(atoi(year), months[strings.ToLower(mon)], atoi(day))}
	}
	take(dayMonth, func(m []string) []string { return named(m, m[2], m[1], m[3]) })
	take(monthDay, func(m []string) []string { return named(m, m[1], m[2], m[3]) })
	take(slashShort, func(m []string) []string {
		var alts []string
		if validMD(atoi(m[2]), atoi(m[1])) {
			alts = append(alts, dateKey(0, atoi(m[2]), atoi(m[1])))
		}
		if validMD(atoi(m[1]), atoi(m[2])) {
			alts = append(alts, dateKey(0, atoi(m[1]), atoi(m[2])))
		}
		return alts
	})
	minutes := func(h, m int, ap string) int {
		switch strings.ToLower(ap) {
		case "pm":
			if h < 12 {
				h += 12
			}
		case "am":
			if h == 12 {
				h = 0
			}
		}
		return h*60 + m
	}
	take(clock, func(m []string) []string {
		h, mi := atoi(m[1]), atoi(m[3])
		if h > 23 || mi > 59 {
			return nil
		}
		alts := []string{"t:" + strconv.Itoa(minutes(h, mi, m[4]))}
		if m[2] == "." && m[4] == "" {
			alts = append(alts, "n:"+trimZeros(m[1]+"."+m[3]))
		}
		return alts
	})
	take(hourAmPm, func(m []string) []string {
		if h := atoi(m[1]); h >= 1 && h <= 12 {
			return []string{"t:" + strconv.Itoa(minutes(h, 0, m[2])), "n:" + strconv.Itoa(h)}
		}
		return nil
	})
	for _, w := range tokenSplit.Split(s, -1) {
		w = strings.TrimRight(w, ".,;:!?")
		if w == "" {
			continue
		}
		if n, ok := numberWords[strings.ToLower(w)]; ok {
			out = append(out, numTok{[]string{"n:" + strconv.Itoa(n)}, false})
			continue
		}
		if !strings.ContainsAny(w, "0123456789") {
			continue
		}
		m := plainNum.FindStringSubmatch(w)
		if m == nil {
			out = append(out, numTok{[]string{"w:" + strings.ToLower(w)}, true}) // a code: v1.10, A4
			continue
		}
		var alts []string
		switch p := m[2]; {
		case thousands.MatchString(p):
			alts = append(alts, "n:"+strings.NewReplacer(".", "", ",", "").Replace(p))
			if strings.Count(p, ".")+strings.Count(p, ",") == 1 {
				alts = append(alts, "n:"+trimZeros(strings.Replace(p, ",", ".", 1)))
			}
		case decimal.MatchString(p):
			alts = append(alts, "n:"+trimZeros(strings.Replace(p, ",", ".", 1)))
		case strings.ContainsAny(p, ".,"):
			alts = append(alts, "w:"+strings.ToLower(w))
		default:
			alts = append(alts, "n:"+trimZeros(p))
		}
		out = append(out, numTok{alts, true})
	}
	return out
}

// trimZeros is a decimal number without leading zeros and without trailing zeros after the point.
func trimZeros(p string) string {
	if strings.Contains(p, ".") {
		p = strings.TrimRight(strings.TrimRight(p, "0"), ".")
	}
	if p = strings.TrimLeft(p, "0"); p == "" || p[0] == '.' {
		p = "0" + p
	}
	return p
}
