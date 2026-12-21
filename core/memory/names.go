package memory

import (
	"regexp"
	"strings"
)

var nameWordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// NormName is a name as words, folded, for comparing two names: «Acme, Inc.» and «acme inc» are the same.
func NormName(s string) string { return strings.Join(nameWordRe.FindAllString(Fold(s), -1), " ") }

// minMentionLen is the shortest name MentionsIn looks for: a name of one or two letters is a word of any text.
const minMentionLen = 3

// MentionsIn reports whether the text holds a name as whole words, folded: «Anna Rossi» in «as Anna Rossi's method».
// Only words are compared; whether the text means that person is for whoever reads it to say. The text is read once,
// whatever the number of names.
func MentionsIn(text string) func(name string) bool {
	t := " " + NormName(text) + " "
	return func(name string) bool {
		n := NormName(name)
		return len(n) >= minMentionLen && strings.Contains(t, " "+n+" ")
	}
}
