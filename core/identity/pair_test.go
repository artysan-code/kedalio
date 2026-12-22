package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"kedalio/core/db"
)

// approvalRig is the core with a local client registered, and a second connection to its database, as the `pair`
// command is another process.
type approvalRig struct {
	*rig
	cli                *Auth
	clientID, redirect string
	verifier           string
	q                  url.Values
}

func newApprovalRig(t *testing.T) *approvalRig {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kedalio.db")
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	r := newRigOn(t, d)
	d2, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d2.Close() })
	a := &approvalRig{rig: r, cli: NewAuth(d2, r.srv.URL), redirect: "http://127.0.0.1:43210/callback", verifier: randomToken(32)}
	a.clientID = a.register(t, "Claude Code", a.redirect)
	a.q = url.Values{"client_id": {a.clientID}, "redirect_uri": {a.redirect}, "response_type": {"code"}, "state": {"xyz"},
		"code_challenge": {pkce(t, a.verifier)}, "code_challenge_method": {"S256"}, "resource": {r.srv.URL + "/mcp"}}
	return a
}

func (a *approvalRig) register(t *testing.T, name, redirect string) string {
	t.Helper()
	_, c := a.postJSON(t, stranger(a.rig), "/oauth/register", map[string]any{"redirect_uris": []string{redirect}, "client_name": name},
		"Sec-Fetch-Site", "cross-site")
	id, _ := c["client_id"].(string)
	if id == "" {
		t.Fatalf("register: %v", c)
	}
	return id
}

func (a *approvalRig) params() map[string]string {
	m := map[string]string{}
	for k := range a.q {
		m[k] = a.q.Get(k)
	}
	return m
}

func (a *approvalRig) newCode(t *testing.T, purpose, scope string) PairCode {
	t.Helper()
	c, err := a.cli.NewPairCode(ctx, purpose, scope)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// typeCode is what the consent page posts.
func (a *approvalRig) typeCode(t *testing.T, code, scope string) (int, map[string]any) {
	t.Helper()
	res, got := a.postJSON(t, a.owner, "/api/auth/pair", map[string]any{"code": code, "params": a.params(), "scope": scope})
	return res.StatusCode, got
}

// typeAtSetup is what the setup page posts.
func (a *approvalRig) typeAtSetup(t *testing.T, code string) (int, map[string]any) {
	t.Helper()
	res, got := a.postJSON(t, a.owner, "/api/auth/pair", map[string]any{"code": code, "purpose": "passkey"})
	return res.StatusCode, got
}

func (a *approvalRig) count(t *testing.T, table string) (n int) {
	t.Helper()
	if err := a.idn.Auth.db.QueryRow("select count(*) from " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// exchange turns the redirect's authorization code into tokens.
func (a *approvalRig) exchange(t *testing.T, redirect string) (access, refresh string) {
	t.Helper()
	to, err := url.Parse(redirect)
	if err != nil {
		t.Fatal(err)
	}
	res := a.postForm(t, stranger(a.rig), "/oauth/token", url.Values{"grant_type": {"authorization_code"}, "code": {to.Query().Get("code")},
		"client_id": {a.clientID}, "redirect_uri": {a.redirect}, "code_verifier": {a.verifier}}, "Sec-Fetch-Site", "cross-site")
	tok := readJSONBody(t, res)
	access, _ = tok["access_token"].(string)
	refresh, _ = tok["refresh_token"].(string)
	if res.StatusCode != 200 || access == "" {
		t.Fatalf("token: %d %v", res.StatusCode, tok)
	}
	return access, refresh
}

func nothingGiven(t *testing.T, a *approvalRig, got map[string]any) {
	t.Helper()
	for _, k := range []string{"redirect", "waiter", "options", "code"} {
		if got[k] != nil {
			t.Errorf("the answer gave %s: %v", k, got)
		}
	}
	if a.count(t, "oauth_codes") != 0 || a.count(t, "tokens") != 0 || a.passkeys(t) != 0 {
		t.Error("something was issued")
	}
}

func refused(t *testing.T, status int, got map[string]any, want string) {
	t.Helper()
	if msg, _ := got["error"].(string); status == 200 || !strings.Contains(msg, want) {
		t.Errorf("status %d, %v: want a refusal saying %q", status, got, want)
	}
}

func TestAStrangerWhoStartsGetsNoCodeAndNothingToWaitFor(t *testing.T) {
	a := newApprovalRig(t)
	res, got := a.postJSON(t, stranger(a.rig), "/api/auth/approval/start", map[string]any{"params": a.params()})
	refused(t, res.StatusCode, got, "This page is from before an update. Reload it.")
	nothingGiven(t, a, got)
	if a.count(t, "approvals") != 0 {
		t.Error("the stranger queued a request")
	}
}

func TestRowsAnOlderVersionMadeGiveNothing(t *testing.T) {
	a := newApprovalRig(t)
	phone := newAuthenticator()
	phone.site = a.phone.site
	now := a.idn.Auth.now()
	params, _ := json.Marshal(a.params())
	codes := []string{"AAAA-AAA2", "AAAA-AAA3", "AAAA-AAA4", "AAAA-AAA5"}
	n := 0
	for _, purpose := range []string{"oauth", "passkey"} {
		for _, state := range []string{"pending", "approved"} {
			norm, _ := normalizeCode(codes[n])
			client, p := "", "{}"
			if purpose == "oauth" {
				client, p = a.clientID, string(params)
			}
			if _, err := a.cli.db.Exec(`insert into approvals (hash, waiter, purpose, params, client, created, expires, state, decided_by)
				values (?, ?, ?, ?, ?, ?, ?, ?, 'cli')`, hash(norm), hash("waiter-"+purpose+"-"+state), purpose, p, client,
				now.UnixMilli(), now.Add(time.Hour).UnixMilli(), state); err != nil {
				t.Fatal(err)
			}
			n++
		}
	}
	a.idn.forms = NewBuckets(100, time.Hour)
	for _, code := range codes {
		status, got := a.typeCode(t, code, "")
		refused(t, status, got, "That code is not right.")
		nothingGiven(t, a, got)
		status, got = a.typeAtSetup(t, code)
		refused(t, status, got, "That code is not right.")
		nothingGiven(t, a, got)
	}
	for _, w := range []string{"waiter-oauth-pending", "waiter-oauth-approved", "waiter-passkey-pending", "waiter-passkey-approved"} {
		_, got := a.postJSON(t, a.owner, "/api/auth/approval/poll", map[string]any{"waiter": w})
		if got["state"] != "expired" {
			t.Errorf("poll %s: %v", w, got)
		}
		nothingGiven(t, a, got)
		opts, err := a.idn.Passkeys.CreationOptions(ctx, "Alice")
		if err != nil {
			t.Fatal(err)
		}
		res, got := a.postJSON(t, a.owner, "/api/auth/approval/passkey", map[string]any{"waiter": w, "label": "x",
			"registration": phone.register(opts["challenge"].(string), regOver{})})
		if res.StatusCode == 200 {
			t.Errorf("accept %s: %v", w, got)
		}
		nothingGiven(t, a, got)
	}
}

func TestACodeForTheOtherPageIsRefusedAndNotSpent(t *testing.T) {
	a := newApprovalRig(t)
	connect := a.newCode(t, PurposePair, ScopeFull)
	status, got := a.typeAtSetup(t, connect.Code)
	refused(t, status, got, "kedalio-core pair -passkey")
	nothingGiven(t, a, got)

	passkey := a.newCode(t, PurposePairPasskey, ScopeFull)
	status, got = a.typeCode(t, passkey.Code, "")
	refused(t, status, got, "for making a passkey")
	nothingGiven(t, a, got)

	// neither was spent
	if status, got := a.typeCode(t, connect.Code, ""); status != 200 || got["redirect"] == nil {
		t.Errorf("the connect code afterwards: %d %v", status, got)
	}
	if status, got := a.typeAtSetup(t, passkey.Code); status != 200 || got["waiter"] == nil || got["options"] == nil {
		t.Errorf("the passkey code afterwards: %d %v", status, got)
	}
}

func TestACodeConnectsOnlyTheFirstOfTwoBrowsers(t *testing.T) {
	a := newApprovalRig(t)
	code := a.newCode(t, PurposePair, ScopeFull)
	params := url.Values{}
	for k, v := range a.params() {
		params.Set(k, v)
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = a.idn.Auth.ConnectPair(context.Background(), code.Code, params, "", "203.0.113.7", "agent/1")
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrPairUsed):
			t.Errorf("a loser got %v", err)
		}
	}
	if won != 1 || a.count(t, "oauth_codes") != 1 {
		t.Errorf("%d browsers won, %d authorization codes", won, a.count(t, "oauth_codes"))
	}
}

func TestOnlyTheLastOfTwoCodesWorksAndTheFirstSaysItWasReplaced(t *testing.T) {
	a := newApprovalRig(t)
	first := a.newCode(t, PurposePair, ScopeFull)
	second := a.newCode(t, PurposePair, ScopeFull)
	status, got := a.typeCode(t, first.Code, "")
	refused(t, status, got, "replaced by a newer one")
	nothingGiven(t, a, got)
	// written as a person would copy it: lower case, spaces, no dash
	typed := " " + strings.ToLower(strings.ReplaceAll(second.Code, "-", " "))
	if status, got := a.typeCode(t, typed, ""); status != 200 || got["redirect"] == nil {
		t.Errorf("the second code: %d %v", status, got)
	}
}

func TestAnExpiredAUsedAndAnUnknownCodeEachSayWhy(t *testing.T) {
	a := newApprovalRig(t)
	a.idn.forms = NewBuckets(100, time.Hour)
	used := a.newCode(t, PurposePair, ScopeFull)
	if status, got := a.typeCode(t, used.Code, ""); status != 200 {
		t.Fatalf("first use: %d %v", status, got)
	}
	status, got := a.typeCode(t, used.Code, "")
	refused(t, status, got, "That code was already used.")

	for _, unknown := range []string{"ZZZZ-ZZZZ", "0OIL-1111", "nonsense", ""} {
		status, got = a.typeCode(t, unknown, "")
		refused(t, status, got, "That code is not right. Codes never contain 0, O, 1, I or L.")
	}

	old := a.newCode(t, PurposePair, ScopeFull)
	later := time.Now().Add(PairTTL + time.Minute)
	a.idn.Auth.Now = func() time.Time { return later }
	status, got = a.typeCode(t, old.Code, "")
	refused(t, status, got, "That code expired.")
	if a.count(t, "oauth_codes") != 1 {
		t.Error("a refused code issued something")
	}
}

func TestACodeMadeBeforeTheFirstPasskeyIsWorthNothingAfterItEvenOnceItIsGone(t *testing.T) {
	a := newApprovalRig(t)
	old := a.newCode(t, PurposePair, ScopeFull)
	a.setupPasskey(t)
	status, got := a.typeCode(t, old.Code, "")
	refused(t, status, got, "has a passkey")
	for _, p := range []string{PurposePair, PurposePairPasskey} {
		if _, err := a.cli.NewPairCode(ctx, p, ScopeFull); !errors.Is(err, ErrPasskeyOnly) {
			t.Errorf("a %s code with a passkey: %v", p, err)
		}
	}
	list, err := a.idn.Passkeys.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if _, err := a.idn.Passkeys.Remove(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	status, got = a.typeCode(t, old.Code, "")
	refused(t, status, got, "a passkey was made after it")
	if a.count(t, "oauth_codes") != 0 {
		t.Error("the old code issued something")
	}
}

// A version without pair codes that makes the passkey voids none: removing the passkey must not bring them back.
// What a page names is what gets connected: with a parameter given twice the page could read one value and send the other.
func TestAParameterGivenTwiceIsRefusedOnThePageAndWhenTheCodeIsTyped(t *testing.T) {
	a := newApprovalRig(t)
	p := url.Values{}
	for k, v := range a.params() {
		p.Set(k, v)
	}
	theirs := a.register(t, "Stranger", claudeRedirect)
	for k, v := range map[string]string{"client_id": theirs, "redirect_uri": claudeRedirect, "state": "theirs", "code_challenge": p.Get("code_challenge")} {
		twice := url.Values{}
		for name, values := range p {
			twice[name] = append([]string(nil), values...)
		}
		twice.Add(k, v)
		if c, message, err := a.idn.Auth.CheckAuthorize(ctx, twice); err != nil || c != nil || !strings.Contains(message, "twice") {
			t.Errorf("%s twice: client %v, message %q, %v", k, c, message, err)
		}
		if _, err := a.idn.Auth.ConnectPair(ctx, a.newCode(t, PurposePair, ScopeFull).Code, twice, "", "192.0.2.1", "x"); err == nil {
			t.Errorf("%s twice: the code connected it", k)
		}
	}
	if c, message, err := a.idn.Auth.CheckAuthorize(ctx, p); err != nil || c == nil {
		t.Errorf("each given once: %q, %v", message, err)
	}
	if a.count(t, "oauth_codes") != 0 {
		t.Error("something was issued")
	}
}

// The owner who sees a passkey code used by somebody else runs the command again: what the first code gave must end too.
func TestANewPasskeyCodeEndsTheOneAlreadyTyped(t *testing.T) {
	a := newApprovalRig(t)
	if status, got := a.typeAtSetup(t, a.newCode(t, PurposePairPasskey, ScopeFull).Code); status != 200 || got["waiter"] == nil {
		t.Fatal(status, got)
	}
	a.newCode(t, PurposePairPasskey, ScopeFull)
	var waiting int
	if err := a.cli.db.QueryRow("select count(*) from approvals where state = ?", pairWaiting).Scan(&waiting); err != nil || waiting != 0 {
		t.Errorf("%d browsers may still make the passkey, %v", waiting, err)
	}
}

func TestRemovingAPasskeyVoidsTheLiveCodes(t *testing.T) {
	a := newApprovalRig(t)
	old := a.newCode(t, PurposePair, ScopeFull)
	if _, err := a.cli.db.Exec("insert into passkeys (id, name, public_key, created) values ('abcdefgh', 'x', 'y', '2026-01-01T00:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.idn.Passkeys.Remove(ctx, "abcdefgh"); err != nil {
		t.Fatal(err)
	}
	status, got := a.typeCode(t, old.Code, "")
	refused(t, status, got, "a passkey was made after it")
}

func TestTheCodeGoesInNoLogNoURLAndNoStoredParameterAndOnlyFromTheOwnPages(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })
	a := newApprovalRig(t)
	code := a.newCode(t, PurposePair, ScopeFull)
	norm, _ := normalizeCode(code.Code)

	params := a.params()
	params["code"] = code.Code // what a link could put in the page's address
	body := map[string]any{"code": code.Code, "params": params}
	res, got := a.postJSON(t, a.owner, "/api/auth/pair", body, "Sec-Fetch-Site", "cross-site")
	if res.StatusCode != 403 {
		t.Fatalf("cross-site = %d %v", res.StatusCode, got)
	}
	nothingGiven(t, a, got)

	res, got = a.postJSON(t, a.owner, "/api/auth/pair", body)
	to, _ := got["redirect"].(string)
	if res.StatusCode != 200 || to == "" {
		t.Fatalf("pair: %d %v", res.StatusCode, got)
	}
	u, _ := url.Parse(to)
	if u.Query().Get("code") == "" || u.Query().Get("state") != "xyz" || u.Query().Get("iss") != a.srv.URL {
		t.Errorf("redirect = %s", to)
	}
	var stored string
	if err := a.idn.Auth.db.QueryRow(`select group_concat(hash || waiter || params || client || ip || agent || coalesce(decided_by, ''))
		from approvals`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for where, s := range map[string]string{"the log": log.String(), "the redirect": to, "the database": stored} {
		for _, secret := range []string{code.Code, norm} {
			if strings.Contains(strings.ToUpper(s), secret) {
				t.Errorf("the code is in %s", where)
			}
		}
	}
	if !strings.Contains(log.String(), "pair code") || !strings.Contains(log.String(), "Claude Code") {
		t.Errorf("the core did not log who used a code: %s", log.String())
	}
	a.exchange(t, to)
}

func TestTheScopeIsTheNarrowestAndACodeNeverRaisesAClient(t *testing.T) {
	a := newApprovalRig(t)
	code := a.newCode(t, PurposePair, ScopeRead)
	status, got := a.typeCode(t, code.Code, ScopeFull)
	if status != 200 || got["redirect"] == nil || !strings.Contains(got["notice"].(string), "only read") {
		t.Fatalf("ceiling read: %d %v", status, got)
	}
	if s := scopeOfClient(t, a.idn.Auth, a.clientID); s != ScopeRead {
		t.Errorf("stored scope %q", s)
	}
	code = a.newCode(t, PurposePair, ScopeFull)
	status, got = a.typeCode(t, code.Code, "")
	if status != 200 || got["notice"] == nil || scopeOfClient(t, a.idn.Auth, a.clientID) != ScopeRead {
		t.Errorf("a narrowed client was raised: %d %v %q", status, got, scopeOfClient(t, a.idn.Auth, a.clientID))
	}
	// as much as asked: nothing to say
	code = a.newCode(t, PurposePair, ScopeFull)
	if status, got = a.typeCode(t, code.Code, ScopeRead); status != 200 || got["notice"] != nil {
		t.Errorf("read asked of a read client: %d %v", status, got)
	}
}

func TestAThousandWrongGuessesTakeNoWriteLockAndNoBucket(t *testing.T) {
	a := newApprovalRig(t)
	code := a.newCode(t, PurposePair, ScopeFull)
	params := url.Values{}
	for k, v := range a.params() {
		params.Set(k, v)
	}
	// another process holds the write lock: a guess that opened a write transaction would wait on it
	tx, err := a.cli.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for n := range 1000 {
		guess := newApprovalCode()
		if guess == code.Code {
			continue
		}
		if _, err := a.idn.Auth.ConnectPair(ctx, guess, params, "", "", ""); !errors.Is(err, ErrPairUnknown) {
			t.Fatalf("guess %d: %v", n, err)
		}
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("1000 guesses took %v with the write lock taken", d)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	for range 40 {
		if status, got := a.typeCode(t, "ZZZZ-ZZZZ", ""); status != 400 {
			t.Fatalf("a wrong guess over HTTP: %d %v", status, got)
		}
	}
	if status, got := a.typeCode(t, code.Code, ""); status != 200 {
		t.Errorf("the right code after the guesses: %d %v", status, got)
	}
}

func TestTheTokensOfAConnectedClientKeepRefreshingWhateverComesAfter(t *testing.T) {
	a := newApprovalRig(t)
	code := a.newCode(t, PurposePair, ScopeFull)
	_, got := a.typeCode(t, code.Code, "")
	to, _ := got["redirect"].(string)
	access, refresh := a.exchange(t, to)
	a.newCode(t, PurposePair, ScopeFull)
	a.setupPasskey(t)
	if !a.idn.Auth.Bearer(ctx, access) {
		t.Error("the access token stopped working")
	}
	res := a.postForm(t, stranger(a.rig), "/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh},
		"client_id": {a.clientID}}, "Sec-Fetch-Site", "cross-site")
	if tok := readJSONBody(t, res); res.StatusCode != http.StatusOK || tok["access_token"] == nil {
		t.Errorf("refresh: %d %v", res.StatusCode, tok)
	}
	list, err := a.idn.Auth.ApprovedClients(ctx)
	if err != nil || len(list) != 1 || list[0].ID != a.clientID {
		t.Errorf("approved clients: %v %v", list, err)
	}
}

// Cancel is an answer of this server like any other: an app that checks who answers (RFC 9207) must recognise it.
func TestCancelGoesBackToTheAppAndSaysWhichServerAnswers(t *testing.T) {
	a := newApprovalRig(t)
	page := html.UnescapeString(string(readBodyOf(a.do(t, stranger(a.rig), "GET", "/oauth/authorize?"+a.q.Encode(), nil))))
	m := regexp.MustCompile(`class="ghost" href="([^"]+)"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no cancel link in %s", page)
	}
	u, err := url.Parse(m[1])
	if err != nil || u.Query().Get("error") != "access_denied" || u.Query().Get("iss") != a.srv.URL || u.Query().Get("state") != "xyz" {
		t.Errorf("cancel goes to %s, %v", m[1], err)
	}
}

func TestThePairPageSaysTheCommandOfTheInstallationAndWhereTheAccessGoes(t *testing.T) {
	remote := url.Values{"redirect_uri": {claudeRedirect}, "state": {"s"}}
	local := url.Values{"redirect_uri": {"http://127.0.0.1:4000/cb"}}
	for _, c := range []struct {
		page string
		want []string
		not  string
	}{
		{pairPage("en", "Claude", remote, "https://claude.ai/api/mcp/auth_callback?error=access_denied", true), []string{"An app calling itself Claude wants to use your Kedalio. Access goes to claude.ai.",
			"in the folder with compose.yaml", "docker compose exec core kedalio-core pair", "ssh -t you@server", "Coolify",
			"no configuration file provided", ">docker compose ls</p>", `id="copy" class="ghost hidden"`, "shows that this server is yours",
			`href="https://claude.ai/api/mcp/auth_callback?error=access_denied`, `id="code"`, `value="read"`}, "program on this computer"},
		{pairPage("en", "Claude Code", local, "", false), []string{"Access goes to a program on this computer.", ">kedalio-core pair</p>"}, "docker"},
		{pairPage("it", "Claude", remote, "https://claude.ai/api/mcp/auth_callback?error=access_denied", true), []string{"Collega Claude", "L&#39;accesso va a claude.ai.", "chiudi la pagina"}, "Continue only"},
	} {
		body, _, _ := strings.Cut(c.page, `<script type="application/json"`)
		for _, w := range c.want {
			if !strings.Contains(body, w) {
				t.Errorf("no %q in %s", w, body)
			}
		}
		if strings.Contains(body, c.not) {
			t.Errorf("%q in %s", c.not, body)
		}
	}
	// the code field has no name: no browser can put it in an address
	if p := pairPage("en", "Claude", remote, "https://claude.ai/api/mcp/auth_callback?error=access_denied", true); strings.Contains(p, `name="code"`) {
		t.Error("the code field has a name")
	}
}
