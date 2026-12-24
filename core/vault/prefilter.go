package vault

import (
	"regexp"
	"strings"
)

// Most texts hold no secret, and the patterns are slow to say so. Each one is kept beside the words it cannot match
// without, and is run only on a text that has one of them.

// pattern is a regexp and its words, in lower case: a match holds at least one of them.
type pattern struct {
	*regexp.Regexp
	words []string
}

// folded is a text in lower case, made once for all the patterns. all is set for a text with ſ or the Kelvin sign,
// which (?i) takes for s and k and ToLower does not: every pattern runs on it.
type folded struct {
	lower string
	all   bool
}

func fold(s string) folded {
	return folded{lower: strings.ToLower(s), all: strings.Contains(s, "\u017f") || strings.Contains(s, "\u212a")}
}

// may reports whether p can match the folded text.
func (f folded) may(p pattern) bool {
	if f.all {
		return true
	}
	for _, w := range p.words {
		if strings.Contains(f.lower, w) {
			return true
		}
	}
	return false
}
