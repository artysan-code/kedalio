package identity

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func (r *rig) getPage(t *testing.T, path string) (*http.Response, string) {
	t.Helper()
	res := r.do(t, r.owner, "GET", path, nil)
	return res, string(readBodyOf(res))
}

func (r *rig) clientNamed(t *testing.T, name string) ClientInfo {
	t.Helper()
	list, err := r.idn.Auth.Clients(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no client named %q in %+v", name, list)
	return ClientInfo{}
}

func TestAccessPageSendsAVisitorWithoutASessionToSignInAndBack(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	r.connectAs(t, "Claude", "https://claude.ai/api/mcp/auth_callback")
	r.owner.Jar = nil // the browser loses its session
	res, _ := r.getPage(t, "/access")
	if res.StatusCode != http.StatusSeeOther && res.StatusCode != http.StatusFound {
		t.Fatalf("status %d", res.StatusCode)
	}
	if loc := res.Header.Get("Location"); loc != "/sign-in?next=%2Faccess" {
		t.Errorf("redirect to %q", loc)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("cache-control %q", res.Header.Get("Cache-Control"))
	}
	// the mutations answer 401 and change nothing
	c := r.clientNamed(t, "Claude")
	if res, _ := r.postJSON(t, r.owner, "/api/access/revoke", map[string]any{"client_id": c.ID}); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("revoke without a session: %d", res.StatusCode)
	}
	if res, _ := r.postJSON(t, r.owner, "/api/access/lower", map[string]any{"client_id": c.ID, "scope": "read"}); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("lower without a session: %d", res.StatusCode)
	}
	if got := r.clientNamed(t, "Claude"); got.Scope != ScopeFull {
		t.Errorf("scope %q", got.Scope)
	}
}

func TestAccessPageListsClientsAndEscapesTheirNames(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	r.connectAs(t, "Claude", "https://claude.ai/api/mcp/auth_callback")
	r.connectAs(t, `<script>alert(1)</script>`, "http://127.0.0.1:43210/callback")
	res, body := r.getPage(t, "/access")
	if res.StatusCode != 200 {
		t.Fatalf("status %d", res.StatusCode)
	}
	if strings.Contains(body, "<script>alert") {
		t.Error("a client's name is in the page unescaped")
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") || !strings.Contains(body, "Claude") || !strings.Contains(body, "claude.ai") {
		t.Errorf("the clients are not listed: %s", body)
	}
	if !strings.Contains(body, "kedalio-core clients scope") {
		t.Error("no hint for raising a scope")
	}
	if res.Header.Get("Cache-Control") != "no-store" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("headers: %v", res.Header)
	}
}

func TestAccessPageOmitsAClientThatWasNeverApproved(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	r.connectAs(t, "Claude", "https://claude.ai/api/mcp/auth_callback")
	if _, err := r.idn.Auth.db.ExecContext(ctx, `insert into oauth_clients (id, name, redirects, created) values ('stranger', 'Free Gift Card', '["http://127.0.0.1:1/cb"]', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.idn.Auth.db.ExecContext(ctx, `insert into approvals (hash, waiter, purpose, client, created, expires) values ('h', 'w', 'oauth', 'stranger', 1, 2)`); err != nil {
		t.Fatal(err)
	}
	_, body := r.getPage(t, "/access")
	if strings.Contains(body, "Free Gift Card") || strings.Contains(body, "stranger") {
		t.Error("a client nobody approved is on the page")
	}
	if !strings.Contains(body, "Claude") {
		t.Error("the approved client is missing")
	}
	if all, _ := r.idn.Auth.Clients(ctx); len(all) != 2 {
		t.Errorf("clients list changed: %d", len(all))
	}
}

func TestAccessActsDoNotSpendTheSignInBucket(t *testing.T) {
	r := newRig(t)
	for range 50 {
		r.idn.wait("/api/access/revoke", "203.0.113.9")
	}
	if w := r.idn.wait("/api/auth/passkey", "203.0.113.9"); w != 0 {
		t.Errorf("sign-in delayed %ds by access POSTs", w)
	}
}

func TestAccessRevokeRemovesTheClientAndItsTokens(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	tok := r.connectAs(t, "Claude", "https://claude.ai/api/mcp/auth_callback")
	other := r.connectAs(t, "Claude Code", "http://127.0.0.1:43210/callback")
	c := r.clientNamed(t, "Claude")
	if res, got := r.postJSON(t, r.owner, "/api/access/revoke", map[string]any{"client_id": c.ID}); res.StatusCode != 200 {
		t.Fatalf("revoke: %d %v", res.StatusCode, got)
	}
	if cs, err := r.mcpClient(t, tok); err == nil {
		cs.Close()
		t.Error("the revoked client's token still works")
	}
	if cs, err := r.mcpClient(t, other); err != nil {
		t.Errorf("the other client lost access: %v", err)
	} else {
		cs.Close()
	}
	if _, body := r.getPage(t, "/access"); strings.Contains(body, c.ID) {
		t.Error("the revoked client is still listed")
	}
}

func TestAccessLowersAScopeAndNeverRaisesIt(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	r.connectAs(t, "Claude", "https://claude.ai/api/mcp/auth_callback")
	c := r.clientNamed(t, "Claude")
	r.idn.access = NewBuckets(1000, time.Millisecond) // this test is about the scopes, not the rate
	lower := func(scope string) int {
		res, _ := r.postJSON(t, r.owner, "/api/access/lower", map[string]any{"client_id": c.ID, "scope": scope})
		return res.StatusCode
	}
	if s := lower("inbox"); s != 200 || r.clientNamed(t, "Claude").Scope != ScopeInbox {
		t.Fatalf("full to inbox: %d, now %q", s, r.clientNamed(t, "Claude").Scope)
	}
	for _, s := range []string{"full", "inbox", "bogus", ""} {
		if got := lower(s); got != http.StatusBadRequest {
			t.Errorf("lower to %q: %d", s, got)
		}
		if now := r.clientNamed(t, "Claude").Scope; now != ScopeInbox {
			t.Fatalf("after %q the scope is %q", s, now)
		}
	}
	if s := lower("read"); s != 200 || r.clientNamed(t, "Claude").Scope != ScopeRead {
		t.Fatalf("inbox to read: %d", s)
	}
	if got := lower("inbox"); got != http.StatusBadRequest || r.clientNamed(t, "Claude").Scope != ScopeRead {
		t.Errorf("raising read to inbox: %d, now %q", got, r.clientNamed(t, "Claude").Scope)
	}
}

func TestAccessRefusesAForeignOriginAndAnUnknownClient(t *testing.T) {
	r := newRig(t)
	r.setupPasskey(t)
	r.connectAs(t, "Claude", "https://claude.ai/api/mcp/auth_callback")
	c := r.clientNamed(t, "Claude")
	for _, path := range []string{"/api/access/revoke", "/api/access/lower"} {
		res, _ := r.postJSON(t, r.owner, path, map[string]any{"client_id": c.ID, "scope": "read"}, "Sec-Fetch-Site", "cross-site")
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s from another origin: %d", path, res.StatusCode)
		}
	}
	if got := r.clientNamed(t, "Claude"); got.Scope != ScopeFull {
		t.Errorf("a foreign post changed the scope to %q", got.Scope)
	}
	for _, path := range []string{"/api/access/revoke", "/api/access/lower"} {
		res, _ := r.postJSON(t, r.owner, path, map[string]any{"client_id": "nope", "scope": "read"})
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("%s with an unknown client: %d", path, res.StatusCode)
		}
	}
}

func TestSignInPageLinksToAccess(t *testing.T) {
	if !strings.Contains(signInPage("en", "", true), `href="/access"`) {
		t.Error("the signed-in section does not link to /access")
	}
}
