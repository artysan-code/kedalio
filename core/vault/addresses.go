package vault

import (
	"regexp"
	"strings"
	"unicode"
)

// What an address carries that must not be read back: a password, a token standing as the user, a key in the query.

// credentialsInURL matches an address carrying credentials: postgres://user:password@host/db. The user may be empty
// (redis://:password@host), and a password with an @ in it is taken whole.
var credentialsInURL = pattern{regexp.MustCompile(`://[^/@\s]*:[^/@\s]+(?:@[^/@\s?#"'<>]*)*@`), []string{"@"}}

const (
	urlCredentialsHidden = "://‹user›:‹password›@"
	urlTokenHidden       = "://‹password›@"
)

// slashPassword is a password with a / in it. The user has no dot and the password does not start as a port does, so
// that host.com:8443/users/a@b is left alone.
var slashPassword = pattern{regexp.MustCompile(`://[\w%+-]*:(?:[^\s/?#@\d$<{][^\s/?#@]*|\d+[^\s/?#@\d][^\s/?#@]*)/[^\s?#@]*@(?:[^/@\s?#"'<>]*@)*`), []string{"@"}}

// tokenUser is a user that may be a token with no password: https://TOKEN@host.
var tokenUser = pattern{regexp.MustCompile(`://[\w~-]{16,}@`), []string{"@"}}

// queryKey is a key in the query of an address.
var queryKey = pattern{regexp.MustCompile(`(?i)([?&](?:api_key|apikey|access_token|token|key)=)([\w.~%+/-]{16,})`), []string{"key=", "token="}}

const (
	kindAddress = "credentials in an address"
	kindQuery   = "key in an address"
)

var addressRules = []struct {
	pattern
	kind string
	// hide is what a match becomes: the match itself when it holds no secret
	hide func(m string) string
}{
	{credentialsInURL, kindAddress, func(string) string { return urlCredentialsHidden }},
	{slashPassword, kindAddress, func(m string) string {
		// with no digit it is rather localhost:PORT/@vite
		if _, password, _ := strings.Cut(m[len("://"):], ":"); !strings.ContainsFunc(password, unicode.IsDigit) {
			return m
		}
		return urlCredentialsHidden
	}},
	{tokenUser, kindAddress, func(m string) string {
		if !strings.ContainsFunc(m, unicode.IsDigit) {
			return m
		}
		return urlTokenHidden
	}},
	{queryKey, kindQuery, func(m string) string {
		name, value, _ := strings.Cut(m, "=")
		// a long name of a sort order or a page has few digits; a random key has letters and several
		digits := 0
		for _, r := range value {
			if unicode.IsDigit(r) {
				digits++
			}
		}
		if digits < 3 || !strings.ContainsFunc(value, unicode.IsLetter) {
			return m
		}
		return name + "=" + Hidden
	}},
}

// hideAddresses is a text with what its addresses carry replaced, how many replacements, and of which kinds.
func hideAddresses(s string) (out string, n int, kinds []string) {
	f := fold(s)
	for _, rule := range addressRules {
		if !f.may(rule.pattern) {
			continue
		}
		found := 0
		s = rule.ReplaceAllStringFunc(s, func(m string) string {
			// a placeholder matches its own pattern: it is left as it is
			if m == urlCredentialsHidden {
				return m
			}
			r := rule.hide(m)
			if r != m {
				found++
			}
			return r
		})
		if found > 0 && (len(kinds) == 0 || kinds[len(kinds)-1] != rule.kind) {
			kinds = append(kinds, rule.kind)
		}
		n += found
	}
	return s, n, kinds
}
