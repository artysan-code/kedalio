package identity

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
)

func TestNormalizeCodeAcceptsTheCodeInAnyCaseWithDashOrSpacesAndNothingElse(t *testing.T) {
	for in, want := range map[string]string{
		"4F7K-92QD":   "4F7K92QD",
		"4f7k92qd":    "4F7K92QD",
		" 4f7k 92qd ": "4F7K92QD",
		"4F7K-92Q":    "",
		"4F7K-92QDX":  "",
		"4F7K-92Q0":   "", // 0, O, 1, I and L are not in the alphabet: a typo must not land on another code
		"4F7K-92QO":   "",
		"4F7K-92Q1":   "",
		"4F7K-92QI":   "",
		"4F7K-92QL":   "",
		"4F7K_92QD":   "",
		"":            "",
	} {
		got, ok := normalizeCode(in)
		if got != want || ok != (want != "") {
			t.Errorf("normalizeCode(%q) = %q, %v", in, got, ok)
		}
	}
}

func TestANewCodeIsEightSymbolsOfTheAlphabetShownInTwoGroups(t *testing.T) {
	seen := map[string]bool{}
	for n := 0; n < 200; n++ {
		c := newApprovalCode()
		if len(c) != 9 || c[4] != '-' {
			t.Fatalf("code %q is not XXXX-XXXX", c)
		}
		if _, ok := normalizeCode(c); !ok {
			t.Fatalf("code %q does not normalize", c)
		}
		seen[c] = true
	}
	if len(seen) < 199 {
		t.Errorf("%d distinct codes of 200: not random", len(seen))
	}
}

const claudeRedirect = "https://claude.ai/api/mcp/auth_callback"

// approvalParams registers a client with the redirect and returns the authorization request it would send.
func approvalParams(t *testing.T, a *Auth, name, redirect string) url.Values {
	t.Helper()
	r, err := a.Register(ctx, map[string]any{"client_name": name, "redirect_uris": []any{redirect}})
	if err != nil || r.Status != 201 {
		t.Fatalf("register: %v %v", r, err)
	}
	return url.Values{"client_id": {r.JSON["client_id"].(string)}, "redirect_uri": {redirect}, "response_type": {"code"},
		"code_challenge": {strings.Repeat("a", 43)}, "code_challenge_method": {"S256"}, "state": {"st"}}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func testAuth(t *testing.T) (*Auth, *clock) {
	t.Helper()
	a := NewAuth(testDB(t), testURL)
	if err := Migrate(ctx, a.db); err != nil {
		t.Fatal(err)
	}
	c := &clock{time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)}
	a.Now = c.now
	return a, c
}

func TestAPairCodeIsStoredHashedNeverAsItself(t *testing.T) {
	a, _ := testAuth(t)
	c, err := a.NewPairCode(ctx, PurposePair, ScopeFull)
	if err != nil {
		t.Fatal(err)
	}
	norm, _ := normalizeCode(c.Code)
	var stored, waiter string
	if err := a.db.QueryRow("select hash, waiter from approvals").Scan(&stored, &waiter); err != nil {
		t.Fatal(err)
	}
	if stored != hash(norm) || c.ID != stored || strings.Contains(stored+waiter, norm) {
		t.Errorf("stored %q %q", stored, waiter)
	}
	if !c.Expires.Equal(a.now().Add(PairTTL)) {
		t.Errorf("expires %v", c.Expires)
	}
}

func TestPairStatusSaysWhoUsedTheCodeOrWhyNobodyCan(t *testing.T) {
	for redirect, kind := range map[string]string{claudeRedirect: "cloud: claude.ai", "http://127.0.0.1:4000/cb": "local program"} {
		a, c := testAuth(t)
		code, _ := a.NewPairCode(ctx, PurposePair, ScopeInbox)
		if u, err := a.PairStatus(ctx, code.ID); err != nil || u.Used || u.Ended != nil {
			t.Fatalf("waiting: %+v %v", u, err)
		}
		p := approvalParams(t, a, "Claude", redirect)
		if _, err := a.ConnectPair(ctx, code.Code, p, "", "203.0.113.7", "agent/1"); err != nil {
			t.Fatal(err)
		}
		u, err := a.PairStatus(ctx, code.ID)
		if err != nil || !u.Used || u.ClientName != "Claude" || u.Kind != kind || u.IP != "203.0.113.7" || u.Scope != ScopeInbox ||
			u.ClientID != p.Get("client_id") {
			t.Errorf("used: %+v %v", u, err)
		}
		old, _ := a.NewPairCode(ctx, PurposePair, ScopeFull)
		newer, _ := a.NewPairCode(ctx, PurposePair, ScopeFull)
		if u, _ := a.PairStatus(ctx, old.ID); u.Ended != ErrPairReplaced {
			t.Errorf("replaced: %+v", u)
		}
		c.t = c.t.Add(PairTTL)
		if u, _ := a.PairStatus(ctx, newer.ID); u.Ended != ErrPairExpired {
			t.Errorf("expired: %+v", u)
		}
	}
}

func TestAClientConnectedWithAPairCodeOutlivesThePurgeAndRevokingItDropsItsRows(t *testing.T) {
	a, c := testAuth(t)
	p := approvalParams(t, a, "Claude", claudeRedirect)
	code, _ := a.NewPairCode(ctx, PurposePair, ScopeFull)
	if _, err := a.ConnectPair(ctx, code.Code, p, "", "", ""); err != nil {
		t.Fatal(err)
	}
	// registered two hours ago and no token yet
	a.db.Exec("update oauth_clients set created = ?", c.t.Add(-2*time.Hour).UTC().Format(time.RFC3339))
	a.db.Exec("delete from oauth_codes")
	if _, err := a.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if list, err := a.ApprovedClients(ctx); err != nil || len(list) != 1 {
		t.Fatalf("approved: %v %v", list, err)
	}
	if ok, err := a.RevokeClient(ctx, p.Get("client_id")); err != nil || !ok {
		t.Fatal(ok, err)
	}
	var n int
	a.db.QueryRow("select count(*) from approvals").Scan(&n)
	if n != 0 {
		t.Error("revoking left its rows")
	}
}

func TestMigrationAddsApprovalsToADatabaseAtStepOne(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := db.Migrate(ctx, d, "identity", steps[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("insert into oauth_clients values ('c', 'n', '[]', 'now'); insert into passkeys values ('p', 'n', 'k', 'now', null)"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.QueryRow("select count(*) from approvals").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow("select count(*) from oauth_clients").Scan(&n); err != nil || n != 1 {
		t.Errorf("the old client is gone: %d %v", n, err)
	}
}
