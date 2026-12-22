package identity

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Once the owner has a passkey, codes approve nothing (ADR 0013).

// stranger is someone else's program: no cookie, the headers it likes.
// stranger is a browser with no session.
func stranger(r *rig) *http.Client { return &http.Client{CheckRedirect: r.owner.CheckRedirect} }

func (r *rig) passkeys(t *testing.T) int {
	t.Helper()
	n, err := r.idn.Passkeys.Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// The check that counts is where the code is spent: a code made while there was no passkey is refused after one, also
// when the passkey was written through another connection of the database a moment earlier.
func TestACodeIsRefusedWhenAPasskeyAppearsBeforeItIsTyped(t *testing.T) {
	a := newApprovalRig(t)
	connect, setup := a.newCode(t, PurposePair, ScopeFull), a.newCode(t, PurposePairPasskey, ScopeFull)
	if _, err := a.cli.db.Exec("insert into passkeys (id, name, public_key, created) values ('first', 'phone', 'k', 'x')"); err != nil {
		t.Fatal(err)
	}
	status, got := a.typeCode(t, connect.Code, "")
	refused(t, status, got, "has a passkey")
	status, got = a.typeAtSetup(t, setup.Code)
	refused(t, status, got, "has a passkey")
	if n := a.codes(t); n != 0 || a.passkeys(t) != 1 {
		t.Errorf("%d oauth codes, %d passkeys", n, a.passkeys(t))
	}
}

// Of two passkey codes typed one after the other only the newer one makes the passkey: the older may be somebody else's.
func TestOnlyTheNewerOfTwoTypedPasskeyCodesMakesAPasskey(t *testing.T) {
	i := testIdentity(t)
	older, o1 := approvedPasskey(t, i)
	newer, o2 := approvedPasskey(t, i)
	if err := i.passkeyAccept(ctx, older, newAuthenticator().register(o1["challenge"].(string), regOver{}), "older"); err == nil {
		t.Error("the older made a passkey")
	}
	if err := i.passkeyAccept(ctx, newer, newAuthenticator().register(o2["challenge"].(string), regOver{}), "newer"); err != nil {
		t.Fatal(err)
	}
	if n, _ := i.Passkeys.Count(ctx); n != 1 {
		t.Errorf("%d passkeys", n)
	}
	// nor once that one is removed and codes work again
	list, _ := i.Passkeys.List(ctx)
	if _, err := i.Passkeys.Remove(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	for name, waiter := range map[string]string{"older": older, "newer": newer} {
		opts, _ := i.Passkeys.CreationOptions(ctx, "Alice")
		if err := i.passkeyAccept(ctx, waiter, newAuthenticator().register(opts["challenge"].(string), regOver{}), name); err == nil {
			t.Errorf("the %s made a passkey after the first was removed", name)
		}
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
	for _, body := range []map[string]any{{"params": a.params(), "code": "ZZZZ-ZZZZ"}, {"purpose": "passkey", "code": "ZZZZ-ZZZZ"}} {
		res, got := a.postJSON(t, stranger(a.rig), "/api/auth/pair", body)
		if res.StatusCode != 403 || got["redirect"] != nil || got["waiter"] != nil {
			t.Errorf("pair %v: %d %v", body["purpose"], res.StatusCode, got)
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
		if status, got := a.typeCode(t, a.newCode(t, PurposePair, ScopeFull).Code, ""); status != 200 || got["redirect"] == nil {
			t.Fatalf("pair: %d %v", status, got)
		}
	}
	connect()
	a.addPasskey(t, a.phone)
	if _, err := a.cli.NewPairCode(ctx, PurposePair, ScopeFull); !errors.Is(err, ErrPasskeyOnly) {
		t.Errorf("a code with a passkey: %v", err)
	}
	if _, err := a.idn.Passkeys.Remove(ctx, a.phone.id()); err != nil {
		t.Fatal(err)
	}
	connect()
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
