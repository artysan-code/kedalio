package main

import (
	"context"
	"strings"
	"testing"

	"kedalio/core/identity"
)

// A code for another person: the owner is told to give it to them, and what that means; the app is named after them.
func TestPairForAnotherPerson(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	a := dataAuth(t, dir)
	code, out, done := startPair(t, context.Background(), dir, "-for", "Marta Neri", "-public-url", "https://core.example.com")
	for _, want := range []string{"Give it only to Marta Neri", "will read everything in this memory", "a Kedalio of their own"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in: %s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "Give it to nobody") {
		t.Errorf("it says to give it to nobody: %s", out.String())
	}
	p := authorization(t, a, "Claude · Alice", "https://claude.ai/api/mcp/auth_callback")
	if _, err := a.ConnectPair(context.Background(), code, p, "", "203.0.113.7", "Firefox/1"); err != nil {
		t.Fatal(err)
	}
	ended(t, done)
	// the name an app gave itself says nothing of whose it is
	if !strings.Contains(out.String(), `"Claude · Marta Neri"`) {
		t.Errorf("used by: %s", out.String())
	}

	for _, args := range [][]string{{"-for", ""}, {"-for", "  "}, {"-for", "x\x1b[2J"}, {"-for", "Alice · Bob"}, {"-for", "[cloud]"}, {"-for", strings.Repeat("a", 60)}, {"-for", "Marta", "-passkey"}} {
		if err := runPair(context.Background(), append([]string{"-data", dir}, args...), &strings.Builder{}, true); err == nil {
			t.Errorf("%q made a code", args)
		}
	}
}

// Without -for an app cannot dress up as somebody's.
func TestPairTakesNoPersonFromTheAppsOwnName(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	a := dataAuth(t, dir)
	c, err := a.NewPairCode(context.Background(), identity.PurposePair, identity.ScopeFull)
	if err != nil {
		t.Fatal(err)
	}
	p := authorization(t, a, "Claude · Alice", "https://claude.ai/api/mcp/auth_callback")
	if _, err := a.ConnectPair(context.Background(), c.Code, p, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if u, err := a.PairStatus(context.Background(), c.ID); err != nil || u.ClientName != "Claude" {
		t.Errorf("named %q, %v", u.ClientName, err)
	}
}
