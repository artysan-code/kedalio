package identity

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAClientConnectsWithAPairCodeAndTheBrowserGetsNoSession(t *testing.T) {
	a := newApprovalRig(t)

	// the page is side-effect free: a link scanner opening it makes nothing
	res := a.do(t, a.owner, "GET", "/oauth/authorize?"+a.q.Encode(), nil)
	page := string(readBodyOf(res))
	if res.StatusCode != 200 || !strings.Contains(page, `data-view="pair"`) || !strings.Contains(page, `name="client_id"`) {
		t.Fatalf("pair page: %d %s", res.StatusCode, page)
	}
	if a.count(t, "approvals") != 0 {
		t.Fatal("opening the page made a row")
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Error("the pair page has no CSP")
	}

	code := a.newCode(t, PurposePair, ScopeFull)
	status, got := a.typeCode(t, code.Code, "")
	if status != 200 || got["redirect"] == nil || got["notice"] != nil {
		t.Fatalf("pair: %d %v", status, got)
	}
	to, _ := url.Parse(got["redirect"].(string))
	if to.Query().Get("state") != "xyz" || to.Query().Get("iss") != a.srv.URL || to.Scheme+"://"+to.Host+to.Path != a.redirect {
		t.Fatalf("redirect: %v", got)
	}
	access, _ := a.exchange(t, got["redirect"].(string))
	s, err := a.mcpClient(t, access)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if tools, err := s.ListTools(ctx, &sdk.ListToolsParams{}); err != nil || len(tools.Tools) == 0 {
		t.Fatalf("tools: %v %v", tools, err)
	}
	// typing a code gave the browser no session: the next one is the pair page again
	if page := string(readBodyOf(a.do(t, a.owner, "GET", "/oauth/authorize?"+a.q.Encode(), nil))); !strings.Contains(page, `data-view="pair"`) {
		t.Error("a pair code gave the browser a session")
	}
}

func TestARequestThatCannotBeAnsweredCostsNoCode(t *testing.T) {
	a := newApprovalRig(t)
	code := a.newCode(t, PurposePair, ScopeFull)
	good := a.q.Get("client_id")
	a.q.Set("client_id", "nobody")
	status, got := a.typeCode(t, code.Code, "")
	refused(t, status, got, "unknown client")
	a.q.Set("client_id", good)
	if status, got = a.typeCode(t, code.Code, ""); status != 200 {
		t.Errorf("the code afterwards: %d %v", status, got)
	}
}

func TestAPageOfAnOlderVersionIsToldToReload(t *testing.T) {
	r := newRig(t)
	if _, got := r.postJSON(t, r.owner, "/api/auth/approval/poll", map[string]any{"waiter": "x"}); got["state"] != "expired" {
		t.Errorf("poll: %v", got)
	}
	if res, _ := r.postJSON(t, r.owner, "/api/auth/approval/cancel", map[string]any{"waiter": "x"}); res.StatusCode != http.StatusOK {
		t.Errorf("cancel: %d", res.StatusCode)
	}
}

func TestAPasskeySessionKeepsTheOneClickConsent(t *testing.T) {
	a := newApprovalRig(t)
	a.setupPasskey(t)
	page := string(readBodyOf(a.do(t, a.owner, "GET", "/oauth/authorize?"+a.q.Encode(), nil)))
	if !strings.Contains(page, `data-view="consent"`) {
		t.Fatalf("a signed-in owner did not get the consent page: %s", page)
	}
	if !strings.Contains(page, "Kedalio cannot check this") {
		t.Errorf("the consent page does not warn about the name: %s", page)
	}
	// signed out, with a passkey, the page offers the passkey and no code
	a.postJSON(t, a.owner, "/api/auth/sign-out", nil)
	page = string(readBodyOf(a.do(t, a.owner, "GET", "/oauth/authorize?"+a.q.Encode(), nil)))
	if !strings.Contains(page, `data-view="passkey-only"`) || !strings.Contains(page, `href="/sign-in?next=`) || strings.Contains(page, `id="code"`) {
		t.Errorf("the page does not offer only the passkey: %s", page)
	}
}

func TestThePairPageOffersNoPasskeyLinkWhenThereIsNone(t *testing.T) {
	a := newApprovalRig(t)
	if page := string(readBodyOf(a.do(t, a.owner, "GET", "/oauth/authorize?"+a.q.Encode(), nil))); strings.Contains(page, "/sign-in?next=") {
		t.Error("a passkey link with no passkey")
	}
}

func TestMakingAPasskeyGivesNoSession(t *testing.T) {
	r := newRig(t)
	r.addPasskey(t, r.phone)
	// a passkey is no session: the browser still has to sign in with it
	var sessions int
	if err := r.idn.Auth.db.QueryRow("select count(*) from sessions").Scan(&sessions); err != nil || sessions != 0 {
		t.Errorf("making a passkey made %d sessions (%v)", sessions, err)
	}
}

func TestThePasskeyStepIsNotReachableWithoutACode(t *testing.T) {
	r := newRig(t)
	if res, _ := r.postJSON(t, r.owner, "/api/auth/pair", map[string]any{"purpose": "admin"}); res.StatusCode != 400 {
		t.Errorf("unknown purpose = %d", res.StatusCode)
	}
	if res, _ := r.postJSON(t, r.owner, "/api/auth/approval/passkey", map[string]any{"waiter": "x"}); res.StatusCode != 400 {
		t.Errorf("passkey with no code = %d", res.StatusCode)
	}
	// the setup routes of the link are gone
	for _, p := range []string{"/api/setup/options", "/api/setup/accept"} {
		if res, _ := r.postJSON(t, r.owner, p, map[string]any{"token": "x"}); res.StatusCode == 200 {
			t.Errorf("%s still answers", p)
		}
	}
}
