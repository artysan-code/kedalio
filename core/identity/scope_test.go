package identity

import (
	"testing"

	"kedalio/core/db"
)

// A client registered before scopes exist keeps what it had: full. The migration adds the column with that default.
func TestTheScopeMigrationKeepsEveryExistingClientAtFull(t *testing.T) {
	d := testDB(t)
	if err := db.Migrate(ctx, d, "identity", steps[:3]); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, "insert into oauth_clients (id, name, redirects, created) values ('c1', 'Claude', '[]', '2026-11-01T00:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `insert into approvals (hash, waiter, purpose, created, expires) values ('h', 'w', 'oauth', 1, 2)`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"oauth_clients", "approvals"} {
		var scope string
		if err := d.QueryRowContext(ctx, "select scope from "+table).Scan(&scope); err != nil || scope != "full" {
			t.Errorf("%s: scope %q, %v", table, scope, err)
		}
	}
	// and a second Migrate changes nothing
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
}

func scopeOfClient(t *testing.T, a *Auth, id string) string {
	t.Helper()
	list, err := a.Clients(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == id {
			return c.Scope
		}
	}
	t.Fatalf("no client %s", id)
	return ""
}

func TestAnApprovalWithAScopeNarrowsTheClientAndNeverRaisesIt(t *testing.T) {
	a, _ := testAuth(t)
	p := approvalParams(t, a, "Claude Code", "http://127.0.0.1:43210/callback")
	id := p.Get("client_id")
	if got := scopeOfClient(t, a, id); got != "full" {
		t.Fatalf("a new client starts at %q", got)
	}
	code, _, _, err := a.StartApproval(ctx, "oauth", p, "203.0.113.7", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.DecideScope(ctx, code, true, "cli", "root"); err == nil {
		t.Error("an unknown scope was accepted")
	}
	if v, err := a.ShowApproval(ctx, code); err != nil || v.State != "pending" {
		t.Fatalf("a refused scope decided the approval: %+v %v", v, err)
	}
	if _, err := a.DecideScope(ctx, code, true, "cli", "read"); err != nil {
		t.Fatal(err)
	}
	if got := scopeOfClient(t, a, id); got != "read" {
		t.Errorf("approved at read, the client has %q", got)
	}
	var recorded string
	if err := a.db.QueryRowContext(ctx, "select scope from approvals where client = ?", id).Scan(&recorded); err != nil || recorded != "read" {
		t.Errorf("the approval recorded %q, %v", recorded, err)
	}
	// a later approval at full (the old Decide) does not widen it
	code2, _, _, err := a.StartApproval(ctx, "oauth", p, "203.0.113.7", "")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := a.Decide(ctx, code2, true, "cli"); err != nil || v.Scope != "read" {
		t.Fatalf("approving at full a client at read: scope %q, %v", v.Scope, err)
	}
	if got := scopeOfClient(t, a, id); got != "read" {
		t.Errorf("a second approval widened the client to %q", got)
	}
	// a denial changes nothing either
	code3, _, _, _ := a.StartApproval(ctx, "oauth", p, "203.0.113.7", "")
	if _, err := a.DecideScope(ctx, code3, false, "cli", "inbox"); err != nil {
		t.Fatal(err)
	}
	if got := scopeOfClient(t, a, id); got != "read" {
		t.Errorf("a denial changed the scope to %q", got)
	}
}

func TestSetClientScopeChangesTheTokensAlreadyIssued(t *testing.T) {
	a, _ := testAuth(t)
	p := approvalParams(t, a, "Claude Code", "http://127.0.0.1:43210/callback")
	id := p.Get("client_id")
	tx, _ := a.db.BeginTx(ctx, nil)
	pair, err := a.pair(ctx, tx, id, "fam")
	if err != nil {
		t.Fatal(err)
	}
	_ = tx.Commit()
	access, _ := pair["access_token"].(string)
	if got, err := a.ScopeOf(ctx, access); err != nil || got != "full" {
		t.Fatalf("scope of a fresh token: %q %v", got, err)
	}
	for _, s := range []string{"inbox", "read", "full"} {
		if ok, err := a.SetClientScope(ctx, id, s); !ok || err != nil {
			t.Fatalf("set %s: %v %v", s, ok, err)
		}
		if got, _ := a.ScopeOf(ctx, access); got != s {
			t.Errorf("after set %s the token's client has %q", s, got)
		}
		if got := scopeOfClient(t, a, id); got != s {
			t.Errorf("listed as %q after set %s", got, s)
		}
	}
	if _, err := a.SetClientScope(ctx, id, "admin"); err == nil {
		t.Error("an unknown scope was accepted")
	}
	if ok, err := a.SetClientScope(ctx, "nobody", "read"); ok || err != nil {
		t.Errorf("an unknown client: %v %v", ok, err)
	}
	if got, err := a.ScopeOf(ctx, "not-a-token"); got != "" || err != nil {
		t.Errorf("an unknown token: %q %v", got, err)
	}
}
