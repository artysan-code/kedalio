package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
)

// The short code a pair code is made of (pair.go), and what is shared with the passkey flow.
//
// Once there is a passkey there are no codes (ADR 0013): whoever asked for a code gets what it connects, so a code
// relayed to the owner would let a stranger in. A passkey cannot be relayed that way.

const (
	approvalAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ" // no 0, O, 1, I, L: a typo must not land on another code
	approvalLen      = 8
	maxParamLen      = 2048
	maxAgentLen      = 200
)

// PurposePasskey is the purpose of the row a passkey writes to add another one (setup.go).
const PurposePasskey = "passkey"

// ErrPasskeyOnly is what a code gets once there is a passkey: there are none then (ADR 0013).
var ErrPasskeyOnly = errors.New("this Kedalio has a passkey: codes no longer connect clients or add passkeys")

// InvalidRequestError is an authorization request that cannot be answered; Message is what the page shows.
type InvalidRequestError struct{ Message string }

func (e *InvalidRequestError) Error() string { return e.Message }

// newApprovalCode is eight symbols of the alphabet, shown XXXX-XXXX.
func newApprovalCode() string {
	// 31 does not divide 256: bytes from 248 up are dropped so that every symbol is as likely as any other
	const limit = 256 - 256%len(approvalAlphabet)
	var sb strings.Builder
	buf := make([]byte, 16)
	for sb.Len() < approvalLen+1 {
		if _, err := rand.Read(buf); err != nil {
			panic("identity: no randomness: " + err.Error())
		}
		for _, b := range buf {
			if int(b) >= limit {
				continue
			}
			if sb.Len() == 4 {
				sb.WriteByte('-')
			}
			sb.WriteByte(approvalAlphabet[int(b)%len(approvalAlphabet)])
			if sb.Len() == approvalLen+1 {
				break
			}
		}
	}
	return sb.String()
}

// normalizeCode is the code as kept (upper case, no dash or spaces); ok is false for what cannot be a code.
func normalizeCode(s string) (string, bool) {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(s))
	if len(s) != approvalLen || strings.Trim(s, approvalAlphabet) != "" {
		return "", false
	}
	return s, true
}

// cleanLine is a caller's text made safe for a terminal and a log: no control characters, cut short.
func cleanLine(s string, n int) string {
	return truncate(strings.Map(func(r rune) rune {
		if unsafeRune(r) {
			return ' '
		}
		return r
	}, s), n)
}

// describeClient is where a client's redirects point and what kind of client that makes it.
func describeClient(redirects []string) (host, kind string, local bool) {
	host = redirectHost(redirects)
	if local = !isRemote(redirects); local {
		return host, "local program", true
	}
	return host, "cloud: " + host, false
}

// The scopes a client can be connected with (mcp/scope.go gives them their meaning), narrowest first.
const (
	ScopeRead  = "read"
	ScopeInbox = "inbox"
	ScopeFull  = "full"
)

// ValidScope is whether s is one of the three scopes.
func ValidScope(s string) bool { return s == ScopeRead || s == ScopeInbox || s == ScopeFull }

func scopeRank(s string) int {
	switch s {
	case ScopeFull:
		return 3
	case ScopeInbox:
		return 2
	}
	return 1 // read, and anything unknown: the narrowest
}

func hasPasskey(ctx context.Context, q rowQuerier) (has bool, err error) {
	err = q.QueryRowContext(ctx, "select exists(select 1 from passkeys)").Scan(&has)
	return has, err
}
