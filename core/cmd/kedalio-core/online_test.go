package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kedalio/core/instance"
	"kedalio/core/online"
)

// pretend is a Tailscale and a service manager in memory: what they were told is what they answer.
type pretend struct {
	mu                       sync.Mutex
	installed, signed, allow bool // allow: the owner said yes in Tailscale's page
	operator                 bool
	stuck                    bool // refuses to close
	starting                 int  // how many times it still answers that it is starting
	name                     string
	port                     string // what 443 leads to
	asked                    []string
	onAsk                    func(string)
}

func (p *pretend) run(_ context.Context, live io.Writer, name string, args ...string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	k := strings.Join(args, " ")
	p.asked = append(p.asked, k)
	if p.onAsk != nil {
		p.onAsk(k)
	}
	host := p.name + ".example.ts.net"
	switch {
	case strings.HasPrefix(k, "status"):
		if p.starting > 0 {
			p.starting--
			return `{"BackendState":"Starting"}`, nil
		}
		if !p.signed {
			return `{"BackendState":"NeedsLogin"}`, nil
		}
		return fmt.Sprintf(`{"BackendState":"Running","Self":{"DNSName":"%s.","KeyExpiry":"2027-06-22T10:00:00Z"}}`, host), nil
	case strings.HasPrefix(k, "set --hostname="):
		p.name = strings.TrimPrefix(k, "set --hostname=")
	case k == "funnel status --json":
		if p.port == "" {
			return "{}", nil
		}
		return fmt.Sprintf(`{"TCP":{"443":{"HTTPS":true}},"Web":{"%s:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:%s"}}}},"AllowFunnel":{"%[1]s:443":true}}`, host, p.port), nil
	case strings.HasPrefix(k, "funnel --bg"):
		if !p.operator {
			return "", errors.New("Access denied: serve config denied")
		}
		if !p.allow {
			io.WriteString(orDiscard(live), "\nFunnel is not enabled on your tailnet.\nTo enable, visit:\n\n         https://login.tailscale.com/f/funnel?node=abc\n\n")
			return "", nil // and exits 0
		}
		io.WriteString(orDiscard(live), "Available on the internet:\n\nhttps://noise.example/\n")
		p.port = args[len(args)-1]
	case k == "funnel --https=443 off" && p.stuck:
		return "", errors.New("Access denied: serve config denied")
	case k == "funnel --https=443 off":
		p.port = ""
	}
	return "", nil
}

func orDiscard(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}

// output is a buffer two goroutines may use.
type output struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) { o.mu.Lock(); defer o.mu.Unlock(); return o.b.Write(p) }
func (o *output) String() string              { o.mu.Lock(); defer o.mu.Unlock(); return o.b.String() }

func onlineFixture(t *testing.T) (*onlineEnv, *pretend, *output, string) {
	t.Helper()
	data := t.TempDir()
	ctx, stop := context.WithCancel(t.Context())
	i, err := instance.Options{Data: data, Token: strings.Repeat("t", 32), Language: "English", Zone: "UTC"}.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	i.Close()
	p := &pretend{installed: true, signed: true, allow: true, operator: true, name: "alices-laptop"}
	out := &output{}
	e := &onlineEnv{
		out: out, in: bufio.NewReader(strings.NewReader("\n")), goos: "linux", user: "alice", program: "/bin/kedalio-core", run: p.run,
		look: func(string) (string, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if !p.installed {
				return "", errors.New("not found")
			}
			return "/usr/bin/tailscale", nil
		},
		exists:  func(f string) bool { _, err := os.Stat(f); return err == nil },
		service: online.Service{GOOS: "windows"}, // none: it stays in the terminal
		poll:    5 * time.Millisecond, patience: 5 * time.Second, warmup: time.Second,
	}
	// port 443 of the address: a TLS proxy to whatever the pretend Tailscale publishes
	e.checker = pretendInternet(t, func() string { p.mu.Lock(); defer p.mu.Unlock(); return p.port }, nil)
	return e, p, out, data
}

func waitFor(t *testing.T, out *output, what string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if strings.Contains(out.String(), what) {
			return
		}
	}
	t.Fatalf("never said %q:\n%s", what, out)
}

func TestOnlineWholeWalk(t *testing.T) {
	e, p, out, data := onlineFixture(t)
	e.tty = true
	p.installed, p.signed, p.allow = false, false, false
	e.in = bufio.NewReader(strings.NewReader("bad name\nkedalio\n"))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- runOnline(ctx, []string{"-data", data}, e) }()
	set := func(f func()) { p.mu.Lock(); f(); p.mu.Unlock() }

	waitFor(t, out, "https://tailscale.com/install.sh")
	set(func() { p.installed = true })
	waitFor(t, out, "not signed in")
	set(func() { p.signed = true })
	waitFor(t, out, "Letters, digits and hyphens only")
	waitFor(t, out, "https://login.tailscale.com/f/funnel?node=abc")
	set(func() { p.allow = true })
	waitFor(t, out, "Your address  https://kedalio.example.ts.net")
	waitFor(t, out, "Waiting for your passkey")
	if !strings.Contains(out.String(), "https://kedalio.example.ts.net/setup") {
		t.Fatal(out)
	}
	exec := func(q string) {
		t.Helper()
		d, err := openData(data)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec("insert into passkeys (id, name, public_key, created) values ('a', 'phone', 'x', '2026-12-24')")
	waitFor(t, out, "https://kedalio.example.ts.net/mcp")
	// a stranger who only registered is not Claude connecting
	exec(`insert into oauth_clients (id, name, redirects, created) values ('c', 'Claude', '["https://claude.ai/api/mcp/auth_callback"]', '2026-12-24')`)
	time.Sleep(50 * time.Millisecond)
	if strings.Contains(out.String(), "Connected.") {
		t.Fatal("a registration passed for a sign-in")
	}
	exec(`insert into tokens (hash, kind, client, family, expires, created) values ('h', 'access', 'c', 'f', 99999999999999, '2026-12-24')`)
	waitFor(t, out, "Connected.")
	waitFor(t, out, "Keep this window open")
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if p.port != "" || !strings.Contains(out.String(), "Closed again") {
		t.Fatalf("still open: %q\n%s", p.port, out)
	}
	if strings.Contains(out.String(), "noise.example") {
		t.Fatal("Tailscale's own report is in the walk")
	}
	if s, _ := online.Load(data); s.Open || s.Address != "https://kedalio.example.ts.net" {
		t.Fatalf("%+v", s)
	}
}

// An assistant runs it: it is never asked anything, and it never sees the code of the passkey.
func TestOnlineWithoutTerminalKeepsTheCode(t *testing.T) {
	e, p, out, data := onlineFixture(t)
	p.starting = 3 // the computer was just turned on: nobody is told to sign in
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- runOnline(ctx, []string{"-data", data}, e) }()
	waitFor(t, out, "Keep this window open")
	stop()
	<-done
	if s := out.String(); strings.Contains(s, "Type ") || !strings.Contains(s, "in your own terminal") {
		t.Fatal(s)
	}
}

func TestOnlineSaysWhatIsMissing(t *testing.T) {
	for want, change := range map[string]func(*pretend){
		"install.sh":        func(p *pretend) { p.installed = false },
		"not signed in":     func(p *pretend) { p.signed = false },
		"--operator=alice":  func(p *pretend) { p.operator = false },
		"already published": func(p *pretend) { p.port = "3000" },
	} {
		e, p, out, data := onlineFixture(t)
		change(p)
		before := p.port
		err := runOnline(t.Context(), []string{"-data", data}, e)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v\n%s", want, err, out)
		}
		if p.port != before {
			t.Errorf("%s: left %q published", want, p.port)
		}
		if s, _ := online.Load(data); s.Open {
			t.Errorf("%s: says it is open", want)
		}
	}
}

// What opens in an unsafe way is closed at once, not reported and left.
func TestOnlineClosesWhatIsNotSafe(t *testing.T) {
	e, p, out, data := onlineFixture(t)
	e.checker = pretendInternet(t, func() string { p.mu.Lock(); defer p.mu.Unlock(); return p.port }, func(r *http.Request) string {
		return r.Header.Get("X-Forwarded-For") // the visitor's own word
	})
	err := runOnline(t.Context(), []string{"-data", data}, e)
	if err == nil || !strings.Contains(err.Error(), "not safe") || p.port != "" {
		t.Fatalf("%v %q\n%s", err, p.port, out)
	}
}

func TestOnlineKeepsTheAddressOfThePasskey(t *testing.T) {
	e, p, _, data := onlineFixture(t)
	(&online.Settings{Address: "https://old-name.example.ts.net", Way: online.WayTailscale}).Save(data)
	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("insert into passkeys (id, name, public_key, created) values ('a', 'phone', 'x', '2026-12-24')"); err != nil {
		t.Fatal(err)
	}
	d.Close()
	err = runOnline(t.Context(), []string{"-data", data}, e)
	if err == nil || !strings.Contains(err.Error(), "--hostname=old-name") || p.port != "" {
		t.Fatalf("%v %q", err, p.port)
	}
}

func TestOnlineStatusAndOff(t *testing.T) {
	e, p, out, data := onlineFixture(t)
	if err := runOnline(t.Context(), []string{"status", "-data", data}, e); err != nil || !strings.Contains(out.String(), "Closed") {
		t.Fatal(err, out)
	}
	if err := runOnline(t.Context(), []string{"off", "-data", data}, e); err != nil || !strings.Contains(out.String(), "never open") {
		t.Fatal(err, out)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- runOnline(ctx, []string{"-data", data}, e) }()
	waitFor(t, out, "Keep this window open")
	if err := runOnline(t.Context(), []string{"status", "-data", data}, e); err != nil || !strings.Contains(out.String(), "Open since") {
		t.Fatal(err, out)
	}
	if err := runOnline(t.Context(), []string{"pack", "-data", data, filepath.Join(t.TempDir(), "p")}, e); err == nil {
		t.Fatal("packed a memory that is still open")
	}
	if err := runOnline(t.Context(), []string{"off", "-data", data}, e); err != nil || p.port != "" {
		t.Fatal(err, p.port)
	}
	// every command it names can be pasted: this memory is not in the usual folder
	if !strings.Contains(out.String(), "kedalio-core online off -data "+data) {
		t.Fatal(out)
	}
	if !strings.Contains(out.String(), "no longer leads here") {
		t.Fatal(out)
	}
	stop()
	<-done
	pkg, to := filepath.Join(t.TempDir(), "p"), filepath.Join(t.TempDir(), "to")
	if err := runOnline(t.Context(), []string{"pack", "-data", data, pkg}, e); err != nil {
		t.Fatal(err)
	}
	if err := runOnline(t.Context(), []string{"unpack", "-data", to, pkg}, e); err != nil || !strings.Contains(out.String(), "whole:") {
		t.Fatal(err, out)
	}
}

// Closing that did not work is never told as closed, now or later.
func TestOnlineOffThatFailsStaysOpen(t *testing.T) {
	e, p, out, data := onlineFixture(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- runOnline(ctx, []string{"-data", data}, e) }()
	waitFor(t, out, "Keep this window open")
	p.mu.Lock()
	p.stuck = true
	p.mu.Unlock()
	if err := runOnline(t.Context(), []string{"off", "-data", data}, e); err == nil || !strings.Contains(err.Error(), "not everything was closed") {
		t.Fatal(err)
	}
	if s, _ := online.Load(data); !s.Open {
		t.Fatal("the settings say closed while the address is published")
	}
	// nor where the program that publishes it is not found: nobody can tell, so it is not said closed
	p.mu.Lock()
	p.stuck, p.installed = false, false
	p.mu.Unlock()
	if err := runOnline(t.Context(), []string{"off", "-data", data}, e); err == nil || !strings.Contains(err.Error(), "may still be published") {
		t.Fatalf("without tailscale: %v", err)
	}
	if s, _ := online.Load(data); !s.Open || strings.Contains(out.String(), "Closed: ") {
		t.Fatalf("said closed while the address is published: %s", out)
	}
	// and the way out for who took Tailscale away is said
	if err := runOnline(t.Context(), []string{"off", "-data", data}, e); err == nil || !strings.Contains(err.Error(), "online.json") || strings.Contains(err.Error(), "by hand") {
		t.Fatalf("no way out, or one that needs the program that is gone: %v", err)
	}
	// a computer that was given another name since publishes the same port under it
	p.mu.Lock()
	p.installed, p.name = true, "alices-other-name"
	p.mu.Unlock()
	p.mu.Lock()
	p.stuck = false
	p.mu.Unlock()
	if err := runOnline(t.Context(), []string{"off", "-data", data}, e); err != nil {
		t.Fatal(err)
	}
	// the window that held it ends by itself
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server in the other terminal goes on")
	}
}

// From the background to a terminal: the program in the background does not stay behind.
func TestOnlineHereTakesOverFromTheService(t *testing.T) {
	e, p, out, data := onlineFixture(t)
	home := t.TempDir()
	e.service = online.Service{GOOS: "linux", Home: home, UID: 1000, Run: p.run}
	if err := e.service.Start(t.Context(), "/bin/kedalio-core", data); err != nil {
		t.Fatal(err)
	}
	(&online.Settings{Address: "https://alices-laptop.example.ts.net", Way: online.WayTailscale, IPHeader: "x-forwarded-for", Open: true, Service: true}).Save(data)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- runOnline(ctx, []string{"-here", "-data", data}, e) }()
	waitFor(t, out, "Keep this window open")
	if left, _ := filepath.Glob(filepath.Join(home, ".config/systemd/user/*")); len(left) != 0 {
		t.Fatal("the service is still installed:", left)
	}
	stop()
	<-done
	if p.port != "" {
		t.Fatal("still published")
	}
}

// The last one is in charge: a window left open from before neither blocks the next run nor closes it when it goes.
func TestOnlineLastRunIsInCharge(t *testing.T) {
	e, p, out, data := onlineFixture(t)
	first := make(chan error, 1)
	fctx, stopFirst := context.WithCancel(t.Context())
	defer stopFirst()
	go func() { first <- runOnline(fctx, []string{"-here", "-data", data}, e) }()
	waitFor(t, out, "Keep this window open")

	e2, out2 := *e, &output{}
	e2.out = out2
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	second := make(chan error, 1)
	go func() { second <- runOnline(ctx, []string{"-here", "-data", data}, &e2) }()
	waitFor(t, out2, "Keep this window open")
	select { // the first ends by itself
	case err := <-first:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first server goes on")
	}
	if strings.Contains(out.String(), "Closed again") || !strings.Contains(out.String(), "no longer holds it") {
		t.Fatal(out)
	}
	if err := runOnline(t.Context(), []string{"status", "-data", data}, e); err != nil {
		t.Fatal("the first window closed what the second opened:", err)
	}
	stop()
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if s, _ := online.Load(data); s.Open || p.port != "" {
		t.Fatalf("%+v %q", s, p.port)
	}
}

// The code of the passkey runs out: in a terminal that means the walk is over, and nothing stays open behind it.
func TestOnlineHereClosesWhenTheWalkFails(t *testing.T) {
	e, p, out, data := onlineFixture(t)
	e.tty, e.patience = true, 700*time.Millisecond
	err := runOnline(t.Context(), []string{"-here", "-data", data}, e)
	if err == nil || !strings.Contains(err.Error(), "the code expired") || p.port != "" || !strings.Contains(out.String(), "Closed again") {
		t.Fatalf("%v %q\n%s", err, p.port, out)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{"/home/alice/.local": "/home/alice/.local", "/a b": "'/a b'", "/it's": `'/it'\''s'`, "/$x": "'/$x'"} {
		if got := shellQuote(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestOnlineUsage(t *testing.T) {
	e, _, _, data := onlineFixture(t)
	for _, args := range [][]string{{"nonsense", "-data", data}, {"off", "-data", data, "extra"}, {"pack", "-data", data}, {"-url", "http://a.example", "-data", data}, {"-data", t.TempDir()}} {
		if err := runOnline(t.Context(), args, e); err == nil {
			t.Error(args, "passed")
		}
	}
	old := geteuid
	geteuid = func() int { return 0 }
	defer func() { geteuid = old }()
	if err := runOnline(t.Context(), []string{"-data", data}, e); err == nil || !strings.Contains(err.Error(), "root") {
		t.Fatal(err)
	}
}

// pretendInternet is port 443 of any *.example.ts.net: a TLS proxy to the port that is published now, which writes the
// visitor's address as Tailscale does (replacing what the request says) unless visitor says otherwise.
func pretendInternet(t *testing.T, port func() string, visitor func(*http.Request) string) online.Checker {
	t.Helper()
	cert, roots := testCertificate(t, "*.example.ts.net")
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if port() == "" {
			panic(http.ErrAbortHandler)
		}
		who := "198.51.100.4"
		if visitor != nil {
			if v := visitor(r); v != "" {
				who = v
			}
		}
		(&httputil.ReverseProxy{ErrorLog: log.New(io.Discard, "", 0), Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(&url.URL{Scheme: "http", Host: "127.0.0.1:" + port()})
			p.Out.Host = p.In.Host
			p.Out.Header.Set("X-Forwarded-For", who)
			p.Out.Header.Set("X-Forwarded-Proto", "https")
		}}).ServeHTTP(w, r)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return online.Checker{
		Roots: roots,
		Lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
		},
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if !strings.HasSuffix(addr, ":443") {
				return nil, errors.New("refused")
			}
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}
}

func testCertificate(t *testing.T, name string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}
