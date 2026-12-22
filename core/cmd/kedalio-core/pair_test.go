package main

import (
	"bytes"
	"context"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"kedalio/core/identity"
)

// dataAuth is the identity on a data folder's database, as the running core has it.
func dataAuth(t *testing.T, dir string) *identity.Auth {
	t.Helper()
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := identity.Migrate(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	return identity.NewAuth(d, "https://core.example.com")
}

// authorization registers a client and returns the request its sign-in page is opened with.
func authorization(t *testing.T, a *identity.Auth, name, redirect string) url.Values {
	t.Helper()
	r, err := a.Register(context.Background(), map[string]any{"client_name": name, "redirect_uris": []any{redirect}})
	if err != nil || r.Status != 201 {
		t.Fatalf("register: %v %v", r, err)
	}
	return url.Values{"client_id": {r.JSON["client_id"].(string)}, "redirect_uri": {redirect},
		"response_type": {"code"}, "code_challenge": {strings.Repeat("a", 43)}, "code_challenge_method": {"S256"}}
}

// terminal is what `pair` writes, readable while it runs.
type terminal struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *terminal) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *terminal) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

var printedCode = regexp.MustCompile(`Code: ([2-9A-Z]{4}-[2-9A-Z]{4}) `)

// once for the whole package, before any test: two `pair` that wait at the same time read it
func init() { pairPoll = 5 * time.Millisecond }

// startPair runs `pair` until it has printed its code, and returns the code and how it ends.
func startPair(t *testing.T, ctx context.Context, dir string, args ...string) (string, *terminal, chan error) {
	t.Helper()
	out, done := &terminal{}, make(chan error, 1)
	go func() { done <- runPair(ctx, append([]string{"-data", dir}, args...), out, true) }()
	for range 500 {
		if m := printedCode.FindStringSubmatch(out.String()); m != nil && strings.Contains(out.String(), "Waiting") {
			return m[1], out, done
		}
		select {
		case err := <-done:
			t.Fatalf("pair ended at once: %v %s", err, out.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatalf("no code: %s", out.String())
	return "", nil, nil
}

func ended(t *testing.T, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pair is still waiting")
	}
}

// The attack `approve` allowed: a stranger opens the sign-in page, gets the owner to approve, and is in.
func TestAStrangerWhoStartsAndAnOwnerWhoApprovesGiveNoAccess(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	a := dataAuth(t, dir)
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	count := func(q string) (n int) {
		t.Helper()
		if err := d.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	p := authorization(t, a, "Claude", "https://claude.ai/api/mcp/auth_callback")
	// what a page of 1.13 left behind, with a code its stranger was shown
	if _, err := d.Exec(`insert into approvals (hash, waiter, purpose, client, created, expires) values ('h', 'w', 'oauth', ?, 0, 99999999999999)`,
		p.Get("client_id")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"AAAA-AAA2"}, {"-yes", "AAAA-AAA2"}, {"-list"}, {"-deny", "AAAA-AAA2"}, {"-deny-all"}, {}} {
		if got := runApprove(args).Error(); !strings.HasPrefix(got, "Since 1.14 the server gives the code. Nothing was approved.") ||
			!strings.Contains(got, "they are trying to get in") || !strings.Contains(got, "`kedalio-core pair`") {
			t.Errorf("%v: %q", args, got)
		}
	}
	if count("select count(*) from approvals where state = 'pending'") != 1 || count("select count(*) from oauth_codes") != 0 ||
		count("select count(*) from tokens") != 0 {
		t.Error("the stranger's request changed")
	}
}

func TestPairWaitsAndSaysWhoUsedTheCode(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	a := dataAuth(t, dir)
	code, out, done := startPair(t, context.Background(), dir, "-public-url", "https://core.example.com/", "-scope", "inbox")
	for _, want := range []string{"(10 minutes, one use). Type it only at https://core.example.com. Give it to nobody, not even an assistant.",
		"Earlier codes no longer work."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in: %s", want, out.String())
		}
	}
	p := authorization(t, a, "Claude\x1b[2J", "https://claude.ai/api/mcp/auth_callback")
	if _, err := a.ConnectPair(context.Background(), code, p, "", "203.0.113.7", "Firefox/1"); err != nil {
		t.Fatal(err)
	}
	ended(t, done)
	got := out.String()
	for _, want := range []string{`calling itself "Claude [2J" (cloud: claude.ai)`, "from 203.0.113.7", "access: inbox",
		"kedalio-core clients revoke " + p.Get("client_id")} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in: %s", want, got)
		}
	}
	if strings.ContainsRune(got, 0x1b) {
		t.Error("an escape sequence reached the terminal")
	}
}

func TestPairSaysWhenANewerCodeReplacedItsOwnAndWhenItIsStopped(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	_, first, firstDone := startPair(t, context.Background(), dir)
	if !strings.Contains(first.String(), "Type it only on the page you opened.") {
		t.Errorf("no address: %s", first.String())
	}
	ctx, stop := context.WithCancel(context.Background())
	_, second, secondDone := startPair(t, ctx, dir)
	ended(t, firstDone)
	if !strings.Contains(first.String(), "replaced by a newer one") {
		t.Errorf("first: %s", first.String())
	}
	stop()
	ended(t, secondDone)
	if !strings.Contains(second.String(), "Stopped waiting. The code stays valid until") {
		t.Errorf("second: %s", second.String())
	}
}

func TestPairRefusesWithoutATerminalAsRootWithAPasskeyAndBadUsage(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	a := dataAuth(t, dir)
	run := func(tty bool, args ...string) (string, error) {
		var out bytes.Buffer
		err := runPair(context.Background(), append([]string{"-data", dir}, args...), &out, tty)
		return out.String(), err
	}
	out, err := run(false, "-passkey")
	if err == nil || out != "" || !strings.Contains(err.Error(), "kedalio-core pair -data "+dir+" -passkey") || !strings.Contains(err.Error(), "ssh -t ") {
		t.Errorf("no terminal: %q %v", out, err)
	}
	for _, args := range [][]string{{"-scope", "root"}, {"extra"}} {
		if _, err := run(true, args...); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	was := geteuid
	geteuid = func() int { return 0 }
	_, err = run(true)
	geteuid = was
	if err == nil || !strings.Contains(err.Error(), "root") {
		t.Errorf("as root: %v", err)
	}
	// none of these made a code
	if _, err := a.ConnectPair(context.Background(), "AAAA-AAA2", authorization(t, a, "Claude", "http://127.0.0.1:1/cb"), "", "", ""); err != identity.ErrPairUnknown {
		t.Errorf("guess: %v", err)
	}
	addPasskeyRow(t, dir, "credential-id-one-aaaaaaaa")
	for _, args := range [][]string{{}, {"-passkey"}} {
		out, err := run(true, args...)
		if err == nil || out != "" || !strings.Contains(err.Error(), "This Kedalio has a passkey") ||
			!strings.Contains(err.Error(), "they are trying to get in") || !strings.Contains(err.Error(), "docs/troubleshooting.md") {
			t.Errorf("%v with a passkey: %q %v", args, out, err)
		}
	}
}
