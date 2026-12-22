package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"time"
)

// A step-up is a passkey assertion for one act, asked on top of the session: a stolen session cookie can open pages and
// read, but cannot do what widens access (connect a client, raise its scope) without the owner's finger on the passkey.

// stepUpTTL is short on purpose: the assertion is made right after the challenge, for the act the owner is looking at.
const stepUpTTL = 60 * time.Second

// Step-up actions: what the assertion is for. A new one is a new constant, never a client-chosen string.
const (
	ActionConsent    = "oauth-consent"
	ActionAddPasskey = "add-passkey"
)

// purposeStepUp starts the purpose of a step-up challenge; a sign-in or registration challenge never matches it, as the
// purpose is compared exactly.
const purposeStepUp = "step-up:"

// ErrStepUp is a step-up that does not hold: no assertion, a challenge that is unknown, used, expired or made for another
// act, an unknown passkey or a bad signature. The act is not done.
var ErrStepUp = errors.New("passkey confirmation failed")

// StepUp is the act a step-up is bound to. The server fills it from the request it is about to execute, never from what
// the client says it is confirming.
type StepUp struct {
	Action, Client, Scope, Nonce, Session string
	// the rest of the consent, as CheckAuthorize accepted it: the passkey signs the whole grant, not only who gets it
	Redirect, Challenge, Resource, State string
}

// purpose is "step-up:" and a hash of the act. Fields are length-prefixed (32 bits, so that no length wraps) so that no
// two acts share a hash by moving a byte between neighbours.
func (s StepUp) purpose() string {
	h := sha256.New()
	for _, f := range []string{s.Action, s.Client, s.Scope, s.Nonce, s.Session, s.Redirect, s.Challenge, s.Resource, s.State} {
		h.Write(binary.BigEndian.AppendUint32(nil, uint32(len(f))))
		h.Write([]byte(f))
	}
	return purposeStepUp + hex.EncodeToString(h.Sum(nil))
}

// StepUpOptions is the challenge for a step-up, as navigator.credentials.get takes it, and the nonce the act will be
// executed with. The act is s without its nonce: the nonce is made here.
func (p *Passkeys) StepUpOptions(ctx context.Context, s StepUp) (map[string]any, string, error) {
	s.Nonce = randomToken(16)
	c, err := p.challengeFor(ctx, s.purpose(), stepUpTTL)
	if err != nil {
		return nil, "", err
	}
	return map[string]any{
		"challenge":        c,
		"rpId":             p.site.RPID,
		"userVerification": "required",
		"allowCredentials": []any{},
		"timeout":          stepUpTTL.Milliseconds(),
	}, s.Nonce, nil
}

// ApplyStepUp checks the assertion against the act and, only if it holds, runs apply, all in one transaction: the
// challenge is spent with the act, so an act that fails leaves the challenge to expire and an assertion that held is
// never usable twice.
func (p *Passkeys) ApplyStepUp(ctx context.Context, s StepUp, a Assertion, apply func(tx *sql.Tx) error) error {
	if !a.clean() || s.Nonce == "" {
		return ErrStepUp
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	c := clientChallenge(a.ClientDataJSON)
	if !p.consumeIn(ctx, tx, c, s.purpose()) {
		return ErrStepUp
	}
	var key string
	if err := tx.QueryRowContext(ctx, "select public_key from passkeys where id = ?", a.Credential).Scan(&key); err != nil {
		return ErrStepUp
	}
	ch, _ := unb64u(c)
	if err := verifyAssertion(a, key, ch, p.site); err != nil {
		return ErrStepUp
	}
	if _, err := tx.ExecContext(ctx, "update passkeys set used = ? where id = ?", p.now().UTC().Format(time.RFC3339), a.Credential); err != nil {
		return err
	}
	if err := apply(tx); err != nil {
		return err
	}
	return tx.Commit()
}
