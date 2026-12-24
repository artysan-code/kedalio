package vault

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Secrets written where the name = value shapes of kvShapes do not look: other names, Markdown, a sentence in Italian or
// English. They refuse an owner's write, so they are stricter: the value must look like a secret.

// strictValue ends before the punctuation that ends a sentence, so that redacting leaves it.
const strictValue = `("[^"\n]*"|'[^'\n]*'|[^\s|]*[^\s|.,;:)\]}"'»])`

// qualifier is what may stand between «password» and its value: del router, per il wifi, for the server.
const qualifier = `(?:\s+(?:(?:del|dello|della|dei|di|per|for|of|to|on)(?:\s+(?:il|lo|la|the|my|our))?\s+|dell['’]\s*)[\p{L}\p{N}_.-]+)`

const isWord = `(?:\s+(?:è|é|e'|is)(?:\s*:\s*|\s+))`

var passWords = []string{"password", "passwd", "passphrase"}

var strictShapesOfPairs = []pattern{
	{regexp.MustCompile(`(?i)(\b(?:(?:[\w.-]*[_-])?pwd|[\w.-]*_pass|(?:[\w.-]*[_-])?api[- ]key)["']?\s*[=:]\s*)` + strictValue),
		[]string{"pwd", "_pass", "api-key", "api key"}},
	// **password**: value
	{regexp.MustCompile(`(?i)(\b[\w.-]*(?:password|passwd|passphrase|secret|token|apikey|api[_ -]key|pwd)(?:\*\*\s*:|\s*:\*\*)\s*)` + strictValue),
		[]string{"password", "passwd", "passphrase", "secret", "token", "apikey", "api_key", "api-key", "api key", "pwd"}},
	// | password | value |
	{regexp.MustCompile(`(?i)(\|[ \t]*\**(?:password|passwd|passphrase|pwd)\**[ \t]*\|[ \t]*)` + strictValue),
		[]string{"password", "passwd", "passphrase", "pwd"}},
	// la password del router è value, the password is value
	{regexp.MustCompile(`(?i)(\b(?:password|passwd|passphrase)` + qualifier + `{0,3}` + isWord + `)` + strictValue), passWords},
	// la password del router: value (without a qualifier it is a pair of kvShapes)
	{regexp.MustCompile(`(?i)(\b(?:password|passwd|passphrase)` + qualifier + `{1,3}\s*:\s*)` + strictValue), passWords},
	// il pin della sim è value; «pin di consegna: 2026» is a line of a list, not a pin
	{regexp.MustCompile(`(?i)(\bpin` + qualifier + `{0,3}` + isWord + `)(\d{4,8})\b`), []string{"pin"}},
}

// pairShapes is every shape of a pair: kvShapes first, then the strict ones.
var pairShapes = slices.Concat(kvShapes, strictShapesOfPairs)

var (
	strictName = regexp.MustCompile(`(?i)api[ -]key|[\w.-]+`)
	// notASecret is what has letters and digits and is none: a password manager, an algorithm, «8-characters», an e-mail
	notASecret = regexp.MustCompile(`(?i)^(?:1password|(?:sha|md|pbkdf|argon|aes|base|utf|rsa|oauth|ed|web)-?\d.*|\d+-?\p{L}+(?:-\p{L}+)*|[^@\s]+@[\w-]+(?:\.[\w-]+)+)$`)
	// numberGoesOn follows digits that are a date, a time or a size, not a pin
	numberGoesOn = regexp.MustCompile(`^[-/.:]\d`)
	aYear        = regexp.MustCompile(`^(?:19|20)\d\d$`)
	// a provider's key is long: «API key: section3.2» says where it is
	apiKeyName = regexp.MustCompile(`(?i)api[ _-]?key`)
)

// strictPair is the pair a match of a strict shape holds, when its value looks like a secret: a pin's digits, or six
// characters or more with a letter and a digit, or with a symbol.
func strictPair(key, val, rest string) (Pair, bool) {
	name := strictName.FindString(key)
	if strings.EqualFold(name, "pin") {
		return Pair{Name: name, value: val}, !numberGoesOn.MatchString(rest) && !aYear.MatchString(val)
	}
	bare := strings.TrimRight(strings.Trim(val, "\"'`*«»()[]"), ".,:;`*")
	switch {
	case len([]rune(bare)) < 6, len(bare) < 16 && apiKeyName.MatchString(name), strings.ContainsAny(bare[:1], "$/~.<{‹"), strings.HasPrefix(bare, "vault:"),
		strings.Contains(bare, "://"), strings.Contains(bare, "]("), envName.MatchString(bare), placeholder.MatchString(bare),
		keyName.MatchString(bare), notASecret.MatchString(bare):
		return Pair{}, false
	}
	mixed := strings.ContainsFunc(bare, unicode.IsLetter) && strings.ContainsFunc(bare, unicode.IsDigit)
	// a ! or ? that ends a sentence is not the symbol of a password
	symbol := strings.ContainsAny(strings.TrimRight(bare, "!?"), "!@#$%^&*+=?|~")
	return Pair{Name: name, value: val}, mixed || symbol
}
