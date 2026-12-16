package memory

import (
	"regexp"
	"strings"
)

var nameWordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// NormName is a name as words, folded, for comparing two names: «Acme, Inc.» and «acme inc» are the same.
func NormName(s string) string { return strings.Join(nameWordRe.FindAllString(Fold(s), -1), " ") }

// minMentionLen is the shortest name Mentions looks for: a name of one or two letters is a word of any text.
const minMentionLen = 3

// Mentions reports whether the text holds the name as whole words, folded: «Anna Rossi» in «as Anna Rossi's method».
// Only words are compared; whether the text means that person is for whoever reads it to say.
func Mentions(text, name string) bool {
	n := NormName(name)
	if len(n) < minMentionLen {
		return false
	}
	return strings.Contains(" "+NormName(text)+" ", " "+n+" ")
}
