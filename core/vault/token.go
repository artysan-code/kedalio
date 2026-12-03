package vault

import (
	"regexp"
	"unicode"
)

// strictShapes are the tokens that cannot be a word: a provider's prefix with the length and charset its keys have.
// A path is a name people choose, so the loose rules of secretValue («sk-» and ten word characters) would refuse
// notes/sk-learn-notes.md; these do not.
var strictShapes = regexp.MustCompile(`(?i)\b(?:gh[pousr]_[a-z0-9]{36,}|github_pat_\w{40,}|akia[a-z0-9]{16}|glpat-[\w-]{20,}|` +
	`sk-ant-[\w-]{20,}|sk-[\w-]{32,}|xox[a-z]-[\w-]{10,}|kdl_[\w-]{10,}|eyJ[\w-]+\.[\w-]+\.[\w-]+)`)

// TokenLike reports whether a text holds a token of a known provider in its real shape: the prefix, then a run that
// mixes letters and digits and is as long as the provider's keys. Known gap, for paths only: a token with no digit in it
// (rare) or glued after an underscore (key_AKIA...) is not caught; bodies keep the full mask.
func TokenLike(s string) bool {
	for _, m := range strictShapes.FindAllString(s, -1) {
		letters, digits := false, false
		for _, r := range m {
			letters = letters || unicode.IsLetter(r)
			digits = digits || unicode.IsDigit(r)
		}
		if letters && digits {
			return true
		}
	}
	return false
}

// WithoutShapes is a text with every loose token shape the mask knows replaced by a plain word: what is left for the
// mask to hide is a value it was given or a credential in an address.
func WithoutShapes(s string) string { return secretValue.ReplaceAllString(s, "x") }
