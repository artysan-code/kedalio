package identity

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// approvedPasskey has a passkey code made and typed, and returns the waiter and the creation options.
func approvedPasskey(t *testing.T, i *Identity) (waiter string, options map[string]any) {
	t.Helper()
	c, err := i.Auth.NewPairCode(ctx, PurposePairPasskey, ScopeFull)
	if err != nil {
		t.Fatal(err)
	}
	if waiter, err = i.Auth.PairPasskey(ctx, c.Code, "", ""); err != nil {
		t.Fatal(err)
	}
	if options, err = i.Passkeys.CreationOptions(ctx, i.opt.Name); err != nil {
		t.Fatal(err)
	}
	return waiter, options
}

func TestAPasskeyIsMadeOnlyAfterAnApprovalAndTheApprovalIsSpent(t *testing.T) {
	i := testIdentity(t)
	phone := newAuthenticator()
	opts, _ := i.Passkeys.CreationOptions(ctx, "Alice")
	if err := i.passkeyAccept(ctx, "nothing", phone.register(opts["challenge"].(string), regOver{}), "x"); err == nil {
		t.Fatal("a passkey was made with no code typed")
	}
	if n, _ := i.Passkeys.Count(ctx); n != 0 {
		t.Fatal("a passkey exists")
	}
	waiter, _ := approvedPasskey(t, i)
	// a registration the server did not ask for does not spend the approval
	if err := i.passkeyAccept(ctx, waiter, phone.register("not-asked", regOver{}), "x"); err == nil {
		t.Error("a registration over an unknown challenge was accepted")
	}
	opts, _ = i.Passkeys.CreationOptions(ctx, "Alice")
	if err := i.passkeyAccept(ctx, waiter, phone.register(opts["challenge"].(string), regOver{}), "laptop"); err != nil {
		t.Fatal(err)
	}
	if n, _ := i.Passkeys.Count(ctx); n != 1 {
		t.Errorf("%d passkeys", n)
	}
	opts, _ = i.Passkeys.CreationOptions(ctx, "Alice")
	if err := i.passkeyAccept(ctx, waiter, newAuthenticator().register(opts["challenge"].(string), regOver{}), "again"); err == nil {
		t.Error("the spent approval made a second passkey")
	}
}

func TestTwoRegistrationsWithTheSameApprovalCannotBothWin(t *testing.T) {
	i := testIdentity(t)
	waiter, _ := approvedPasskey(t, i)
	var regs []Registration
	for n := 0; n < 4; n++ {
		opts, err := i.Passkeys.CreationOptions(ctx, "Alice")
		if err != nil {
			t.Fatal(err)
		}
		regs = append(regs, newAuthenticator().register(opts["challenge"].(string), regOver{}))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for _, reg := range regs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i.passkeyAccept(ctx, waiter, reg, "p") == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if n, _ := i.Passkeys.Count(ctx); won != 1 || n != 1 {
		t.Errorf("won %d, passkeys %d", won, n)
	}
}

func TestAChallengeIsSpentByItsFirstUseAndFitsItsPurposeOnly(t *testing.T) {
	i := testIdentity(t)
	c, _ := i.Passkeys.challenge(ctx, purposeRegister)
	if !i.Passkeys.consume(ctx, c, purposeRegister) || i.Passkeys.consume(ctx, c, purposeRegister) {
		t.Error("a challenge is spent once")
	}
	c, _ = i.Passkeys.challenge(ctx, purposeRegister)
	if i.Passkeys.consume(ctx, c, purposeSignIn) {
		t.Error("a registration challenge signed someone in")
	}
}

// The setup page takes a code: opening /setup (a prefetch, a scanner) starts nothing.
func TestTheSetupPageStartsNothingByItself(t *testing.T) {
	p := setupPage("en", true)
	for _, want := range []string{`data-view="setup"`, `id="create"`, `id="code"`, "lasting key", "docker compose exec core kedalio-core pair -passkey"} {
		if !strings.Contains(p, want) {
			t.Errorf("the setup page lacks %s", want)
		}
	}
}

func TestPasskeysAreListedAndRemovedByIdPrefixAndRemovingOneEndsTheSessions(t *testing.T) {
	i := testIdentity(t)
	var ids []string
	for _, name := range []string{"laptopa", "laptopb"} {
		a := newAuthenticator()
		if err := i.Passkeys.Add(ctx, Credential{ID: a.id(), PublicKey: a.publicKey()}, name); err != nil {
			t.Fatal(err)
		}
	}
	list, err := i.Passkeys.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %v", list, err)
	}
	for _, p := range list {
		ids = append(ids, p.ID)
		if p.Name == "" || p.Created == "" {
			t.Errorf("%+v", p)
		}
	}
	if _, err := i.Auth.NewSession(ctx, "agent"); err != nil {
		t.Fatal(err)
	}
	if _, err := i.Passkeys.Remove(ctx, ""); err == nil {
		t.Error("an empty id removed passkeys")
	}
	if _, err := i.Passkeys.Remove(ctx, "x-no-such"); !errors.Is(err, ErrNoPasskey) {
		t.Errorf("unknown id: %v", err)
	}
	if _, err := i.Passkeys.Remove(ctx, ids[0][:8]); err != nil {
		t.Fatal(err)
	}
	if n, _ := i.Passkeys.Count(ctx); n != 1 {
		t.Errorf("%d passkeys after a removal", n)
	}
	var sessions int
	i.Auth.db.QueryRow("select count(*) from sessions").Scan(&sessions)
	if sessions != 0 {
		t.Errorf("%d sessions survived the removal of a passkey", sessions)
	}
}

func TestAddingAPasskeyIsLoggedWithoutSecrets(t *testing.T) {
	var buf bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(was)
	i := testIdentity(t)
	w, opts := approvedPasskey(t, i)
	a := newAuthenticator()
	reg := a.register(opts["challenge"].(string), regOver{})
	if err := i.passkeyAccept(ctx, w, reg, "my\x1b[2J phone"); err != nil {
		t.Fatal(err)
	}
	log := buf.String()
	if !strings.Contains(log, "passkey added") || !strings.Contains(log, "name=") || strings.ContainsRune(log, 0x1b) {
		t.Errorf("log: %q", log)
	}
	if strings.Contains(log, w) || strings.Contains(log, reg.ID) {
		t.Errorf("a secret or the full id reached the log: %q", log)
	}
}
