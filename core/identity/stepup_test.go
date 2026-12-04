package identity

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"kedalio/core/db"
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

// stepUpFor does what the consent page's script does: asks for the challenge of the consent the form posts and has the
// passkey sign it.
func (r *rig) stepUpFor(t *testing.T, f url.Values) (nonce string, a Assertion) {
	t.Helper()
	res, got := r.postJSON(t, r.owner, "/api/auth/step-up/options", map[string]any{"action": ActionConsent, "client_id": f.Get("client_id"),
		"redirect_uri": f.Get("redirect_uri"), "code_challenge": f.Get("code_challenge"), "resource": f.Get("resource"), "state": f.Get("state")})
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
	nonce, a := r.stepUpFor(t, form)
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
	nonce, a := r.stepUpFor(t, mine)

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
	nonce, a := r.stepUpFor(t, form)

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
		{Action: "a", Client: "b", Scope: "c", Nonce: "d", Session: "e", Redirect: "x"},
		{Action: "a", Client: "b", Scope: "c", Nonce: "d", Session: "e", Challenge: "x"},
		{Action: "a", Client: "b", Scope: "c", Nonce: "d", Session: "e", Resource: "x"},
		{Action: "a", Client: "b", Scope: "c", Nonce: "d", Session: "e", State: "x"},
		// a field longer than 64 KiB does not wrap its length onto a short one
		{Action: strings.Repeat("a", 1<<16), Client: "b", Scope: "c", Nonce: "d", Session: "e"},
	} {
		if seen[v.purpose()] {
			t.Errorf("%+v shares a purpose with another act", v)
		}
		seen[v.purpose()] = true
	}
	long := StepUp{Action: strings.Repeat("a", 1<<16), Client: "b"}
	if long.purpose() == (StepUp{Action: "", Client: "b"}).purpose() {
		t.Error("a 64 KiB field shares a purpose with an empty one")
	}
}

// The passkey signs the whole consent: the same client with another redirect, challenge or state is another act.
func TestAStepUpDoesNotHoldForAnotherPartOfTheConsent(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	form := r.consentForm(t, "Claude Code")
	nonce, a := r.stepUpFor(t, form)
	for k, v := range map[string]string{"state": "other", "code_challenge": pkce(t, "another-verifier"), "resource": r.srv.URL} {
		f := url.Values{}
		for n, x := range form {
			f[n] = x
		}
		f.Set(k, v)
		if res := r.postForm(t, r.owner, "/oauth/authorize", withStepUp(t, f, nonce, a)); res.StatusCode != 403 {
			t.Errorf("a consent with another %s: %d", k, res.StatusCode)
		}
	}
	if n := r.codes(t); n != 0 {
		t.Fatalf("%d codes were issued", n)
	}
	// a request the consent would refuse gets no challenge
	bad := url.Values{"client_id": {form.Get("client_id")}, "redirect_uri": {"http://127.0.0.1:1/elsewhere"}, "code_challenge": {form.Get("code_challenge")}}
	if res, _ := r.postJSON(t, r.owner, "/api/auth/step-up/options", map[string]any{"action": ActionConsent, "client_id": bad.Get("client_id"),
		"redirect_uri": bad.Get("redirect_uri"), "code_challenge": bad.Get("code_challenge")}); res.StatusCode != 400 {
		t.Fatalf("options for an unregistered redirect: %d", res.StatusCode)
	}
}

// On a file database the pool holds several connections: two consents with the same assertion race for the challenge,
// one gets the code and the other a refusal, never a 500 from a busy database.
func TestTwoSimultaneousConsentsWithOneAssertionIssueOneCode(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kedalio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	r := newRigOn(t, d)
	r.setupPasskey(t)
	form := r.consentForm(t, "Claude Code")
	nonce, a := r.stepUpFor(t, form)
	signed := withStepUp(t, form, nonce, a)

	var wg sync.WaitGroup
	start := make(chan struct{})
	status := make([]int, 2)
	for n := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			status[n] = r.postForm(t, r.owner, "/oauth/authorize", signed).StatusCode
		}()
	}
	close(start)
	wg.Wait()
	sort.Ints(status)
	if status[0] != 302 || status[1] != 403 {
		t.Fatalf("statuses %v, want one 302 and one 403", status)
	}
	if n := r.codes(t); n != 1 {
		t.Fatalf("%d codes, want 1", n)
	}
}
