package identity

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Once the owner has a passkey, codes approve nothing (ADR 0013).

// stranger is someone else's program: no cookie, the headers it likes.
func stranger(r *rig) *http.Client { return &http.Client{CheckRedirect: r.owner.CheckRedirect} }

// strangerStarts begins an approval as a stranger does and returns its code and waiter.
func strangerStarts(t *testing.T, r *rig, body map[string]any) (code, waiter string) {
	t.Helper()
	res, got := r.postJSON(t, stranger(r), "/api/auth/approval/start", body)
	code, _ = got["code"].(string)
	waiter, _ = got["waiter"].(string)
	if res.StatusCode != 200 || code == "" || waiter == "" {
		t.Fatalf("start: %d %v", res.StatusCode, got)
	}
	return code, waiter
}

// cloudParams registers a client with claude.ai's callback, as anyone may, and returns its authorization request.
func (a *approvalRig) cloudParams(t *testing.T) map[string]string {
	t.Helper()
	_, c := a.postJSON(t, stranger(a.rig), "/oauth/register", map[string]any{"redirect_uris": []string{claudeRedirect}, "client_name": "Claude"})
	p := a.params()
	p["client_id"], _ = c["client_id"].(string)
	p["redirect_uri"] = claudeRedirect
	return p
}

func (r *rig) passkeys(t *testing.T) int {
	t.Helper()
	n, err := r.idn.Passkeys.Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestARelayedCodeConnectsNothingOnceThereIsAPasskey(t *testing.T) {
	for name, params := range map[string]func(*approvalRig, *testing.T) map[string]string{
		"cloud":    (*approvalRig).cloudParams,
		"loopback": func(a *approvalRig, _ *testing.T) map[string]string { return a.params() },
	} {
		t.Run(name, func(t *testing.T) {
			a := newApprovalRig(t)
			code, waiter := strangerStarts(t, a.rig, map[string]any{"params": params(a, t)})
			a.addPasskey(t, a.phone)
			if _, err := a.cli.Decide(ctx, code, true, "cli"); !errors.Is(err, ErrPasskeyOnly) {
				t.Errorf("approve: %v, want ErrPasskeyOnly", err)
			}
			if got := a.poll(t, waiter); got["state"] != "pending" || got["redirect"] != nil {
				t.Errorf("poll: %v", got)
			}
			if n := a.codes(t); n != 0 {
				t.Errorf("%d oauth codes", n)
			}
		})
	}
}

func TestARelayedSetupCodeAddsNoPasskeyOnceThereIsOne(t *testing.T) {
	a := newApprovalRig(t)
	code, waiter := strangerStarts(t, a.rig, map[string]any{"purpose": "passkey"})
	a.addPasskey(t, a.phone)
	if _, err := a.cli.Decide(ctx, code, true, "cli"); !errors.Is(err, ErrPasskeyOnly) {
		t.Errorf("approve: %v, want ErrPasskeyOnly", err)
	}
	_, got := a.postJSON(t, stranger(a.rig), "/api/auth/approval/poll", map[string]any{"waiter": waiter})
	if opts, _ := got["options"].(map[string]any); opts != nil {
		other := newAuthenticator()
		other.site = a.phone.site
		a.postJSON(t, stranger(a.rig), "/api/auth/approval/passkey", map[string]any{"waiter": waiter,
			"registration": other.register(opts["challenge"].(string), regOver{})})
	}
	if n := a.passkeys(t); n != 1 {
		t.Errorf("%d passkeys", n)
	}
}

// The check that counts is in the decision: a request made while there was no passkey is refused when approved after,
// also when the passkey was written through another connection of the database a moment earlier.
func TestARequestStartedBeforeThePasskeyIsRefusedWhenApprovedAfter(t *testing.T) {
	a := newApprovalRig(t)
	var codes []string
	for _, body := range []map[string]any{{"params": a.params()}, {"purpose": "passkey"}} {
		code, _ := strangerStarts(t, a.rig, body)
		codes = append(codes, code)
	}
	if err := a.idn.Passkeys.Add(ctx, Credential{ID: "first", PublicKey: "k"}, "phone"); err != nil {
		t.Fatal(err)
	}
	for _, code := range codes {
		if _, err := a.cli.Decide(ctx, code, true, "cli"); !errors.Is(err, ErrPasskeyOnly) {
			t.Errorf("approve: %v, want ErrPasskeyOnly", err)
		}
		if v, err := a.cli.ShowApproval(ctx, code); err != nil || v.State != "pending" {
			t.Errorf("a refused approval changed the request: %+v %v", v, err)
		}
		// refusing it still works
		if _, err := a.cli.Decide(ctx, code, false, "cli"); err != nil {
			t.Errorf("deny: %v", err)
		}
	}
}

func TestOnlyTheFirstOfTwoApprovedSetupRequestsMakesAPasskey(t *testing.T) {
	i := testIdentity(t)
	w1, o1 := approvedPasskey(t, i)
	w2, o2 := approvedPasskey(t, i)
	if err := i.passkeyAccept(ctx, w1, newAuthenticator().register(o1["challenge"].(string), regOver{}), "first"); err != nil {
		t.Fatal(err)
	}
	if err := i.passkeyAccept(ctx, w2, newAuthenticator().register(o2["challenge"].(string), regOver{}), "second"); err == nil {
		t.Error("the second made a passkey")
	}
	if n, _ := i.Passkeys.Count(ctx); n != 1 {
		t.Errorf("%d passkeys", n)
	}
	// nor once the first is removed and codes work again
	list, _ := i.Passkeys.List(ctx)
	if _, err := i.Passkeys.Remove(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	opts, _ := i.Passkeys.CreationOptions(ctx, "Alice")
	if err := i.passkeyAccept(ctx, w2, newAuthenticator().register(opts["challenge"].(string), regOver{}), "second"); err == nil {
		t.Error("a request approved before the first passkey made one after it was removed")
	}
}

// The acceptance checks for itself, also when the passkey did not come from it.
func TestAnApprovedSetupRequestMakesNothingWhereThereIsAPasskey(t *testing.T) {
	i := testIdentity(t)
	w, o := approvedPasskey(t, i)
	if _, err := i.Auth.db.Exec("insert into passkeys (id, name, public_key, created) values ('id', 'phone', 'k', 'x')"); err != nil {
		t.Fatal(err)
	}
	if err := i.passkeyAccept(ctx, w, newAuthenticator().register(o["challenge"].(string), regOver{}), "x"); !errors.Is(err, ErrPasskeyOnly) {
		t.Errorf("accept: %v, want ErrPasskeyOnly", err)
	}
}

func TestWithAPasskeyNoCodeIsMadeAndThePagesOfferOnlyThePasskey(t *testing.T) {
	a := newApprovalRig(t)
	a.addPasskey(t, a.phone)
	for _, body := range []map[string]any{{"params": a.params()}, {"purpose": "passkey"}} {
		res, got := a.postJSON(t, stranger(a.rig), "/api/auth/approval/start", body)
		if res.StatusCode != 403 || got["code"] != nil || got["waiter"] != nil {
			t.Errorf("start %v: %d %v", body["purpose"], res.StatusCode, got)
		}
	}
	for _, path := range []string{"/oauth/authorize?" + a.q.Encode(), "/setup"} {
		page := string(readBodyOf(a.do(t, stranger(a.rig), "GET", path, nil)))
		if !strings.Contains(page, `href="/sign-in?next=`) || strings.Contains(page, `id="code"`) || strings.Contains(page, `id="create"`) {
			t.Errorf("%s: %s", path, page)
		}
	}
	a.signIn(t)
	if page := string(readBodyOf(a.do(t, a.owner, "GET", "/setup", nil))); !strings.Contains(page, `data-view="setup-add"`) {
		t.Errorf("a signed-in owner cannot add a passkey: %s", page)
	}
}

// addOptions asks for the step-up of adding a passkey and has the owner's passkey sign it.
func (r *rig) addOptions(t *testing.T) (nonce string, a Assertion) {
	t.Helper()
	res, got := r.postJSON(t, r.owner, "/api/auth/step-up/options", map[string]any{"action": ActionAddPasskey})
	opts, _ := got["options"].(map[string]any)
	nonce, _ = got["nonce"].(string)
	if res.StatusCode != 200 || opts == nil || nonce == "" {
		t.Fatalf("step-up options: %d %v", res.StatusCode, got)
	}
	ch, _ := unb64u(opts["challenge"].(string))
	return nonce, r.phone.assert(ch, assertOver{})
}

// enrol finishes what /api/auth/passkey/add started, with a new authenticator.
func (r *rig) enrol(t *testing.T, waiter string, options map[string]any) (int, *Authenticator) {
	t.Helper()
	phone := newAuthenticator()
	phone.site = r.phone.site
	res, _ := r.postJSON(t, r.owner, "/api/auth/approval/passkey", map[string]any{"waiter": waiter, "label": "second",
		"registration": phone.register(options["challenge"].(string), regOver{})})
	return res.StatusCode, phone
}

func TestAnotherPasskeyIsAddedOnlyWithAStepUpByAnExistingOne(t *testing.T) {
	r := newRig(t)
	r.idn.forms = NewBuckets(100, time.Hour) // more posts than one person makes
	r.setupPasskey(t)
	add := func(c *http.Client, nonce string, a Assertion, headers ...string) (int, map[string]any) {
		res, got := r.postJSON(t, c, "/api/auth/passkey/add", map[string]any{"nonce": nonce, "assertion": a}, headers...)
		return res.StatusCode, got
	}
	nothing := func(what string, status int, got map[string]any) {
		t.Helper()
		if status < 400 || got["waiter"] != nil || got["options"] != nil {
			t.Errorf("%s: %d %v", what, status, got)
		}
	}
	// the cookie alone
	s, got := add(r.owner, "", Assertion{})
	nothing("the session only", s, got)
	// signed for a consent
	form := r.consentForm(t, "Claude Code")
	nonce, a := r.stepUpFor(t, form)
	s, got = add(r.owner, nonce, a)
	nothing("a consent's assertion", s, got)
	// without the session, and from another origin
	nonce, a = r.addOptions(t)
	s, got = add(stranger(r), nonce, a)
	nothing("no session", s, got)
	s, got = add(r.owner, nonce, a, "Sec-Fetch-Site", "same-site")
	nothing("another origin", s, got)
	if res, _ := r.postJSON(t, stranger(r), "/api/auth/step-up/options", map[string]any{"action": ActionAddPasskey}); res.StatusCode != 401 {
		t.Errorf("options without a session: %d", res.StatusCode)
	}

	s, got = add(r.owner, nonce, a)
	waiter, _ := got["waiter"].(string)
	opts, _ := got["options"].(map[string]any)
	if s != 200 || waiter == "" || opts == nil {
		t.Fatalf("add: %d %v", s, got)
	}
	// replayed
	s, got = add(r.owner, nonce, a)
	nothing("a replayed assertion", s, got)

	status, second := r.enrol(t, waiter, opts)
	if status != 200 || r.passkeys(t) != 2 {
		t.Fatalf("enrol: %d, %d passkeys", status, r.passkeys(t))
	}
	if status, _ := r.enrol(t, waiter, opts); status == 200 || r.passkeys(t) != 2 {
		t.Errorf("the spent step-up made a third passkey")
	}
	// the new one signs in
	_, o := r.postJSON(t, r.owner, "/api/auth/passkey/options", nil)
	ch, _ := unb64u(o["challenge"].(string))
	if res, got := r.postJSON(t, stranger(r), "/api/auth/passkey", map[string]any{"assertion": second.assert(ch, assertOver{})}); res.StatusCode != 200 {
		t.Errorf("sign in with the second passkey: %d %v", res.StatusCode, got)
	}
}

// What a passkey confirmed is worth nothing once that passkey is removed.
func TestAStepUpByARemovedPasskeyEnrolsNothing(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	nonce, a := r.addOptions(t)
	_, got := r.postJSON(t, r.owner, "/api/auth/passkey/add", map[string]any{"nonce": nonce, "assertion": a})
	waiter, _ := got["waiter"].(string)
	opts, _ := got["options"].(map[string]any)
	if opts == nil {
		t.Fatalf("add: %v", got)
	}
	if _, err := r.idn.Passkeys.Remove(ctx, r.phone.id()); err != nil {
		t.Fatal(err)
	}
	if status, _ := r.enrol(t, waiter, opts); status == 200 || r.passkeys(t) != 0 {
		t.Errorf("enrol: %d, %d passkeys", status, r.passkeys(t))
	}
}

func TestCodesWorkAgainOnceTheLastPasskeyIsRemoved(t *testing.T) {
	a := newApprovalRig(t)
	connect := func() {
		t.Helper()
		status, s := a.start(t)
		if status != 200 {
			t.Fatalf("start: %d %v", status, s)
		}
		if _, err := a.cli.Decide(ctx, s["code"].(string), true, "cli"); err != nil {
			t.Fatal(err)
		}
		if got := a.poll(t, s["waiter"].(string)); got["redirect"] == nil {
			t.Fatalf("poll: %v", got)
		}
	}
	connect()
	a.addPasskey(t, a.phone)
	if status, _ := a.start(t); status != 403 {
		t.Errorf("start with a passkey: %d", status)
	}
	if _, err := a.idn.Passkeys.Remove(ctx, a.phone.id()); err != nil {
		t.Fatal(err)
	}
	connect()
}

func TestAConnectedClientStillRefreshesAfterAPasskeyIsMade(t *testing.T) {
	a := newApprovalRig(t)
	_, s := a.start(t)
	if _, err := a.cli.Decide(ctx, s["code"].(string), true, "cli"); err != nil {
		t.Fatal(err)
	}
	to, _ := url.Parse(a.poll(t, s["waiter"].(string))["redirect"].(string))
	token := func(f url.Values) map[string]any {
		t.Helper()
		res := a.postForm(t, stranger(a.rig), "/oauth/token", f, "Sec-Fetch-Site", "cross-site")
		got := readJSONBody(t, res)
		if res.StatusCode != 200 {
			t.Fatalf("token: %d %v", res.StatusCode, got)
		}
		return got
	}
	first := token(url.Values{"grant_type": {"authorization_code"}, "code": {to.Query().Get("code")},
		"client_id": {a.clientID}, "redirect_uri": {a.redirect}, "code_verifier": {a.verifier}})
	a.addPasskey(t, a.phone)
	refresh, _ := first["refresh_token"].(string)
	second := token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {a.clientID}})
	s2, err := a.mcpClient(t, second["access_token"].(string))
	if err != nil {
		t.Fatal(err)
	}
	s2.Close()
}

// An approval given before the first passkey is worth nothing when it is collected after, however the passkey got there.
func TestAnApprovalPolledAfterTheFirstPasskeyIssuesNoCode(t *testing.T) {
	for name, enrol := range map[string]func(*approvalRig, *testing.T){
		"at setup": func(a *approvalRig, t *testing.T) { a.addPasskey(t, a.phone) },
		// a row that is just there: the poll's own check, without what making a passkey does
		"in the database": func(a *approvalRig, t *testing.T) {
			if _, err := a.idn.Auth.db.Exec("insert into passkeys (id, name, public_key, created) values ('id', 'phone', 'k', 'x')"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApprovalRig(t)
			code, waiter := strangerStarts(t, a.rig, map[string]any{"params": a.cloudParams(t)})
			if _, err := a.cli.Decide(ctx, code, true, "cli"); err != nil {
				t.Fatal(err)
			}
			enrol(a, t)
			if got := a.poll(t, waiter); got["state"] == "approved" || got["redirect"] != nil {
				t.Errorf("poll: %v", got)
			}
			if n := a.codes(t); n != 0 {
				t.Errorf("%d oauth codes", n)
			}
			if list, err := a.idn.Auth.ApprovedClients(ctx); err != nil || len(list) != 0 {
				t.Errorf("listed as approved: %v %v", list, err)
			}
		})
	}
}

func TestThePasskeyPagesSayHowToGetBackIn(t *testing.T) {
	for lang := range texts {
		for _, p := range []string{passkeyOnlyPage(lang, "Claude", "/x"), setupAddPage(lang, false), setupAddPage(lang, true)} {
			if !strings.Contains(p, "kedalio-core passkeys list") || !strings.Contains(p, "passkeys remove") {
				t.Errorf("%s: %s", lang, p)
			}
		}
	}
}
