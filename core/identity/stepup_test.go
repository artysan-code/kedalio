package identity

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"
)

// consentForm registers a loopback client and returns the form the consent page posts for it, with no step-up.
func (r *rig) consentForm(t *testing.T, name string) url.Values {
	t.Helper()
	anon := &http.Client{CheckRedirect: r.owner.CheckRedirect}
	redirect := "http://127.0.0.1:43210/callback"
	res, client := r.postJSON(t, anon, "/oauth/register", map[string]any{"redirect_uris": []string{redirect}, "client_name": name}, "Sec-Fetch-Site", "cross-site")
	id, _ := client["client_id"].(string)
	if res.StatusCode != 201 || id == "" {
		t.Fatalf("register %s: %d %v", name, res.StatusCode, client)
	}
	return url.Values{"client_id": {id}, "redirect_uri": {redirect}, "response_type": {"code"}, "state": {"s"},
		"code_challenge": {pkce(t, randomToken(32))}, "code_challenge_method": {"S256"}, "resource": {r.srv.URL + "/mcp"}, "decision": {"allow"}}
}

// stepUpFor does what the consent page's script does: asks for the challenge for a client and has the passkey sign it.
func (r *rig) stepUpFor(t *testing.T, clientID string) (nonce string, a Assertion) {
	t.Helper()
	res, got := r.postJSON(t, r.owner, "/api/auth/step-up/options", map[string]any{"action": ActionConsent, "client_id": clientID})
	opts, _ := got["options"].(map[string]any)
	nonce, _ = got["nonce"].(string)
	if res.StatusCode != 200 || opts == nil || nonce == "" {
		t.Fatalf("step-up options: %d %v", res.StatusCode, got)
	}
	ch, _ := unb64u(opts["challenge"].(string))
	return nonce, r.phone.assert(ch, assertOver{})
}

// withStepUp is the form with the step-up fields the page's script adds.
func withStepUp(t *testing.T, f url.Values, nonce string, a Assertion) url.Values {
	t.Helper()
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	out := url.Values{}
	for k, v := range f {
		out[k] = v
	}
	out.Set("step_up_nonce", nonce)
	out.Set("step_up_assertion", string(b))
	return out
}

func (r *rig) codes(t *testing.T) int {
	t.Helper()
	var n int
	if err := r.idn.Auth.db.QueryRow("select count(*) from oauth_codes").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A stolen session cookie is enough to register a client and to ask for consent, but not to get a code: the owner's
// passkey signs the consent.
func TestAStolenSessionCookieAloneCannotReachIssueCode(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	form := r.consentForm(t, "Mallory")

	if res := r.postForm(t, r.owner, "/oauth/authorize", form); res.StatusCode != 403 || res.Header.Get("Location") != "" {
		t.Fatalf("consent with the session only: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	// a made-up step-up is no better
	if res := r.postForm(t, r.owner, "/oauth/authorize", withStepUp(t, form, "nonce", Assertion{Credential: "x", AuthenticatorData: "x", ClientDataJSON: "x", Signature: "x"})); res.StatusCode != 403 {
		t.Fatalf("consent with junk: %d", res.StatusCode)
	}
	if n := r.codes(t); n != 0 {
		t.Fatalf("%d codes were issued", n)
	}
	// the challenge itself needs the session
	anon := &http.Client{CheckRedirect: r.owner.CheckRedirect}
	if res, _ := r.postJSON(t, anon, "/api/auth/step-up/options", map[string]any{"action": ActionConsent, "client_id": form.Get("client_id")}); res.StatusCode != 401 {
		t.Fatalf("step-up options with no session: %d", res.StatusCode)
	}
}

func TestAStepUpAssertionHoldsOnceForItsOwnConsent(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	form := r.consentForm(t, "Claude Code")
	nonce, a := r.stepUpFor(t, form.Get("client_id"))
	signed := withStepUp(t, form, nonce, a)

	if res := r.postForm(t, r.owner, "/oauth/authorize", signed); res.StatusCode != 302 {
		t.Fatalf("consent with a step-up: %d", res.StatusCode)
	}
	// the very same request again: the challenge is spent
	if res := r.postForm(t, r.owner, "/oauth/authorize", signed); res.StatusCode != 403 {
		t.Fatalf("replay: %d", res.StatusCode)
	}
	if n := r.codes(t); n != 1 {
		t.Fatalf("%d codes after a replay, want 1", n)
	}
}

func TestAStepUpForAnotherActIsRefused(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	mine, other := r.consentForm(t, "Mine"), r.consentForm(t, "Other")
	nonce, a := r.stepUpFor(t, mine.Get("client_id"))

	// the assertion for one client does not connect another
	if res := r.postForm(t, r.owner, "/oauth/authorize", withStepUp(t, other, nonce, a)); res.StatusCode != 403 {
		t.Fatalf("an assertion for another client: %d", res.StatusCode)
	}
	// nor does it hold with another nonce
	if res := r.postForm(t, r.owner, "/oauth/authorize", withStepUp(t, mine, "another-nonce", a)); res.StatusCode != 403 {
		t.Fatalf("an assertion with another nonce: %d", res.StatusCode)
	}
	if n := r.codes(t); n != 0 {
		t.Fatalf("%d codes were issued", n)
	}
	// the refusals did not spend it: the owner's own consent still goes through
	if res := r.postForm(t, r.owner, "/oauth/authorize", withStepUp(t, mine, nonce, a)); res.StatusCode != 302 {
		t.Fatalf("the right consent: %d", res.StatusCode)
	}
}

func TestASignInAssertionIsNotAStepUp(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	form := r.consentForm(t, "Claude Code")
	_, opts := r.postJSON(t, r.owner, "/api/auth/passkey/options", nil)
	ch, _ := unb64u(opts["challenge"].(string))
	a := r.phone.assert(ch, assertOver{})

	for _, nonce := range []string{"", "nonce"} {
		if res := r.postForm(t, r.owner, "/oauth/authorize", withStepUp(t, form, nonce, a)); res.StatusCode != 403 {
			t.Fatalf("a sign-in assertion (nonce %q): %d", nonce, res.StatusCode)
		}
	}
	if n := r.codes(t); n != 0 {
		t.Fatalf("%d codes were issued", n)
	}
}

func TestAStepUpChallengeExpiresInAMinute(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	form := r.consentForm(t, "Claude Code")
	start := time.Now()
	nonce, a := r.stepUpFor(t, form.Get("client_id"))

	r.idn.Passkeys.Now = func() time.Time { return start.Add(stepUpTTL + time.Second) }
	if res := r.postForm(t, r.owner, "/oauth/authorize", withStepUp(t, form, nonce, a)); res.StatusCode != 403 {
		t.Fatalf("an expired step-up: %d", res.StatusCode)
	}
	if n := r.codes(t); n != 0 {
		t.Fatalf("%d codes were issued", n)
	}
}

// The purpose is computed from every part of the act: changing any one changes it, and none is confused with its
// neighbour.
func TestStepUpPurposeCoversEveryPart(t *testing.T) {
	base := StepUp{Action: "a", Client: "b", Scope: "c", Nonce: "d", Session: "e"}
	seen := map[string]bool{base.purpose(): true}
	for _, v := range []StepUp{
		{Action: "x", Client: "b", Scope: "c", Nonce: "d", Session: "e"},
		{Action: "a", Client: "x", Scope: "c", Nonce: "d", Session: "e"},
		{Action: "a", Client: "b", Scope: "x", Nonce: "d", Session: "e"},
		{Action: "a", Client: "b", Scope: "c", Nonce: "x", Session: "e"},
		{Action: "a", Client: "b", Scope: "c", Nonce: "d", Session: "x"},
		{Action: "ab", Client: "", Scope: "c", Nonce: "d", Session: "e"},
	} {
		if seen[v.purpose()] {
			t.Errorf("%+v shares a purpose with another act", v)
		}
		seen[v.purpose()] = true
	}
}
