package online

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kedalio/core/instance"
)

// scripted answers a program's calls by their arguments and keeps what was asked.
func scripted(t *testing.T, answers map[string]string, fail map[string]error) (Exec, *[]string) {
	t.Helper()
	var asked []string
	return func(_ context.Context, live io.Writer, name string, args ...string) (string, error) {
		k := strings.Join(args, " ")
		asked = append(asked, k)
		if live != nil {
			io.WriteString(live, answers[k])
		}
		return answers[k], fail[k]
	}, &asked
}

const (
	open443 = `{"TCP":{"443":{"HTTPS":true}},"Web":{"alice.example.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8787"}}}},"AllowFunnel":{"alice.example.ts.net:443":true}}`
	other   = `{"TCP":{"443":{"HTTPS":true}},"Web":{"alice.example.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"}}}}}`
)

func TestTailscaleReadsItsState(t *testing.T) {
	run, _ := scripted(t, map[string]string{"status --json --peers=false": `{"BackendState":"Running","Self":{"DNSName":"Alice.example.ts.net.","KeyExpiry":"2027-06-22T10:00:00Z"}}`}, nil)
	n, err := Tailscale{Run: run}.Node(t.Context())
	if err != nil || n.State != "Running" || n.Host != "alice.example.ts.net" || n.KeyExpiry.Year() != 2027 {
		t.Fatalf("%+v %v", n, err)
	}
	// signed out it answers and also fails: the answer counts
	run, _ = scripted(t, map[string]string{"status --json --peers=false": `{"BackendState":"NeedsLogin","Self":{"DNSName":""}}`},
		map[string]error{"status --json --peers=false": errors.New("exit status 1")})
	if n, err := (Tailscale{Run: run}).Node(t.Context()); err != nil || n.State != "NeedsLogin" {
		t.Fatalf("%+v %v", n, err)
	}
	run, _ = scripted(t, nil, map[string]error{"status --json --peers=false": errors.New("no daemon")})
	if _, err := (Tailscale{Run: run}).Node(t.Context()); err == nil {
		t.Fatal("no answer passed for a state")
	}
}

func TestOpenDoesNotTrustTheExitCode(t *testing.T) {
	// `tailscale funnel` prints a page to open and exits 0 with nothing published
	run, _ := scripted(t, map[string]string{"funnel status --json": "{}"}, nil)
	if err := (Tailscale{Run: run}).Open(t.Context(), "alice.example.ts.net", 8787, nil); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("got %v", err)
	}
}

func TestOpenLeavesWhatIsNotOurs(t *testing.T) {
	run, asked := scripted(t, map[string]string{"funnel status --json": other}, nil)
	ts := Tailscale{Run: run}
	if err := ts.Open(t.Context(), "alice.example.ts.net", 8787, nil); !errors.Is(err, ErrTaken) {
		t.Fatalf("open: %v", err)
	}
	if err := ts.Close(t.Context(), 8787); err != nil {
		t.Fatalf("close: %v", err)
	}
	for _, a := range *asked {
		if a != "funnel status --json" {
			t.Fatalf("changed something that is not ours: %s", a)
		}
	}
}

// What is published is taken off only when all of it is ours; a part that is not makes Close say so and touch nothing.
func TestCloseTakesOffNothingOfSomebodyElse(t *testing.T) {
	const mine, theirs = `"/":{"Proxy":"http://127.0.0.1:8787"}`, `"/":{"Proxy":"http://127.0.0.1:3000"}`
	for name, c := range map[string]struct {
		web string
		off bool
	}{
		"ours on another port":        {`"a.ts.net:443":{"Handlers":{` + theirs + `}},"a.ts.net:8443":{"Handlers":{` + mine + `}}`, false},
		"theirs beside ours on 443":   {`"a.ts.net:443":{"Handlers":{` + mine + `,"/files":{"Proxy":"http://127.0.0.1:3000"}}}`, false},
		"theirs on 443, other name":   {`"a.ts.net:443":{"Handlers":{` + theirs + `}},"old.ts.net:443":{"Handlers":{` + mine + `}}`, false},
		"ours by its other name":      {`"a.ts.net:443":{"Handlers":{"/":{"Proxy":"http://localhost:8787"}}}`, true},
		"ours, on another port too":   {`"a.ts.net:443":{"Handlers":{` + mine + `}},"a.ts.net:8443":{"Handlers":{` + mine + `}}`, true},
		"ours, and theirs on another": {`"a.ts.net:443":{"Handlers":{` + mine + `}},"a.ts.net:8443":{"Handlers":{` + theirs + `}}`, true},
	} {
		run, asked := scripted(t, map[string]string{"funnel status --json": `{"Web":{` + c.web + `}}`, "funnel --https=443 off": ""}, nil)
		if err := (Tailscale{Run: run}).Close(t.Context(), 8787); err == nil {
			t.Errorf("%s: closed, and it is still there", name)
		}
		if slices.Contains(*asked, "funnel --https=443 off") != c.off {
			t.Errorf("%s: asked %v", name, *asked)
		}
	}
	run, _ := scripted(t, map[string]string{"funnel status --json": `{"TCP":{"443":{"TCPForward":"127.0.0.1:8787"}}}`}, nil)
	if err := (Tailscale{Run: run}).Close(t.Context(), 8787); err == nil {
		t.Error("a plain forward to our port is said closed")
	}
}

func TestOpenTwiceAsksOnce(t *testing.T) {
	run, asked := scripted(t, map[string]string{"funnel status --json": open443}, nil)
	if err := (Tailscale{Run: run}).Open(t.Context(), "alice.example.ts.net", 8787, nil); err != nil || len(*asked) != 1 {
		t.Fatalf("%v %v", err, *asked)
	}
}

// The same port by its other name is ours for Open as it is for Close, or Open would call it taken and Close take it off.
func TestOpenKnowsItsPortByBothNames(t *testing.T) {
	run, _ := scripted(t, map[string]string{"funnel status --json": strings.Replace(open443, "127.0.0.1", "localhost", 1)}, nil)
	if err := (Tailscale{Run: run}).Open(t.Context(), "alice.example.ts.net", 8787, nil); err != nil {
		t.Fatal(err)
	}
}

func TestOperator(t *testing.T) {
	run, _ := scripted(t, map[string]string{"funnel status --json": "{}"}, map[string]error{"funnel --bg --yes 8787": errors.New("sending serve config: Access denied: serve config denied")})
	if err := (Tailscale{Run: run}).Open(t.Context(), "alice.example.ts.net", 8787, nil); !errors.Is(err, ErrNeedsOperator) {
		t.Fatalf("got %v", err)
	}
}

func TestCleanAddress(t *testing.T) {
	for in, want := range map[string]string{
		"https://Kedalio.example.com/":     "https://kedalio.example.com",
		"https://kedalio.example.com:443":  "https://kedalio.example.com",
		"http://kedalio.example.com":       "", // in the clear
		"https://kedalio.example.com:8443": "", // Claude connects to 443 only
		"https://kedalio.example.com/mcp":  "",
		"kedalio.example.com":              "",
	} {
		if got, err := CleanAddress(in); got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
}

func TestValidName(t *testing.T) {
	for in, want := range map[string]bool{"kedalio": true, "my-pc2": true, "": false, "-a": false, "a.b": false, "a b": false, "É": false, "--operator": false} {
		if ValidName(in) != want {
			t.Errorf("%q", in)
		}
	}
}

// way is a pretend way in: TLS in front of the handler, with the headers a proxy writes.
type way struct {
	visitor func(r *http.Request) string // what is written in X-Forwarded-For; "" leaves the request's own
	clear   bool                         // also answers without https, and does not say so
}

// site starts the whole thing and gives a checker that reaches it as the internet would.
func site(t *testing.T, w way, core http.Handler) (Checker, Settings) {
	t.Helper()
	s := Settings{Address: "https://example.com", IPHeader: "x-forwarded-for", Way: WayTailscale, Key: "k"}
	seen := func(r *http.Request) string {
		parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if v := strings.TrimSpace(parts[len(parts)-1]); v != "" {
			return v
		}
		return "127.0.0.1"
	}
	back := httptest.NewServer(Handler(core, s, seen))
	t.Cleanup(back.Close)
	u, _ := url.Parse(back.URL)
	front := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(u)
		p.Out.Host = p.In.Host
		if v := w.visitor(p.In); v != "" {
			p.Out.Header.Set("X-Forwarded-For", v)
		} else {
			p.Out.Header["X-Forwarded-For"] = p.In.Header["X-Forwarded-For"]
		}
	}}
	secure := httptest.NewTLSServer(front) // its certificate names example.com
	t.Cleanup(secure.Close)
	plain := httptest.NewServer(front)
	t.Cleanup(plain.Close)
	roots := secure.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return Checker{
		Roots: roots,
		Lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
		},
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			to := secure.Listener.Addr().String()
			if strings.HasSuffix(addr, ":80") {
				if !w.clear {
					return nil, errors.New("refused")
				}
				to = plain.Listener.Addr().String()
			}
			return (&net.Dialer{}).DialContext(ctx, network, to)
		},
	}, s
}

func signIn(open bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			json.NewEncoder(w).Encode(map[string]string{"issuer": "https://example.com"})
		case "/mcp":
			if !open {
				w.WriteHeader(http.StatusUnauthorized)
			}
		default:
			http.NotFound(w, r)
		}
	})
}

func TestCheck(t *testing.T) {
	fixed := func(string) func(*http.Request) string { return func(*http.Request) string { return "198.51.100.4" } }("")
	for name, c := range map[string]struct {
		way    way
		core   http.Handler
		unsafe string // part of the reason; "" is a good address
	}{
		"good": {way{visitor: fixed}, signIn(false), ""},
		"the visitor writes the address": {way{visitor: func(r *http.Request) string {
			if r.Header.Get("X-Forwarded-For") != "" {
				return ""
			}
			return "198.51.100.4"
		}}, signIn(false), "choose the address"},
		"everybody comes from a container's network": {way{visitor: func(*http.Request) string { return "172.17.0.1" }}, signIn(false), "count everybody as one"},
		"everybody looks like one":                   {way{visitor: func(*http.Request) string { return "127.0.0.1" }}, signIn(false), "count everybody as one"},
		"the memory answers a stranger":              {way{visitor: fixed}, signIn(true), "answered a stranger"},
		"it also answers in the clear":               {way{visitor: fixed, clear: true}, signIn(false), "without https"},
	} {
		t.Run(name, func(t *testing.T) {
			ch, s := site(t, c.way, c.core)
			err := ch.Check(t.Context(), s, func(string) {}, func(string) {})
			var u UnsafeError
			if c.unsafe == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.As(err, &u) || !strings.Contains(u.Why, c.unsafe) {
				t.Fatalf("got %v", err)
			}
			if !ch.Answers(t.Context(), s) {
				t.Fatal("an unsafe address passed for a closed one")
			}
		})
	}
}

func TestCheckKnowsAnotherSite(t *testing.T) {
	ch, s := site(t, way{visitor: func(*http.Request) string { return "198.51.100.4" }}, signIn(false))
	s.Key = "another"
	if err := ch.Check(t.Context(), s, func(string) {}, func(string) {}); err == nil || !strings.Contains(err.Error(), "not this Kedalio") {
		t.Fatalf("got %v", err)
	}
	if ch.Answers(t.Context(), s) {
		t.Fatal("another site counts as ours still open")
	}
	// a certificate no authority vouches for
	ch.Roots = nil
	if err := ch.Check(t.Context(), s, func(string) {}, func(string) {}); err == nil {
		t.Fatal("an unknown certificate passed")
	}
}

// A firewall in front that refuses the one request with a false address has not answered the question.
func TestCheckWantsAnAnswerAboutForging(t *testing.T) {
	ch, s := site(t, way{visitor: func(r *http.Request) string {
		if r.Header.Get("X-Forwarded-For") != "" {
			panic(http.ErrAbortHandler)
		}
		return "198.51.100.4"
	}}, signIn(false))
	if err := ch.Check(t.Context(), s, func(string) {}, func(string) {}); err == nil {
		t.Fatal("passed without an answer")
	}
	// behind one's own proxy a private address may be this network's router: said, not refused
	ch, s = site(t, way{visitor: func(*http.Request) string { return "192.168.1.1" }}, signIn(false))
	s.Way = WayOwn
	warned := ""
	if err := ch.Check(t.Context(), s, func(string) {}, func(w string) { warned = w }); err != nil || !strings.Contains(warned, "192.168.1.1") {
		t.Fatal(err, warned)
	}
}

func TestPublicAddress(t *testing.T) {
	for in, want := range map[string]bool{"100.101.102.103": false, "192.168.1.4": false, "127.0.0.1": false, "8.8.8.8": true} {
		if public(netip.MustParseAddr(in)) != want {
			t.Error(in)
		}
	}
}

func TestHandlerAnswersItsOwnNameOnly(t *testing.T) {
	s := Settings{Address: "https://example.com", Key: "k"}
	h := Handler(signIn(false), s, func(*http.Request) string { return "" })
	do := func(method, host, proto string, head map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/.well-known/oauth-authorization-server?a=1", nil)
		r.Host = host
		r.Header.Set("X-Forwarded-Proto", proto)
		for k, v := range head {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if c := do("GET", "example.com", "https", nil).Code; c != 200 {
		t.Error(c)
	}
	// a page in the owner's browser that made its own name lead to 127.0.0.1
	if c := do("GET", "evil.example.org:8787", "", nil).Code; c != http.StatusMisdirectedRequest {
		t.Error(c)
	}
	if w := do("GET", "example.com", "http", nil); w.Code != http.StatusPermanentRedirect || w.Header().Get("Location") != "https://example.com/.well-known/oauth-authorization-server?a=1" {
		t.Error(w.Code, w.Header())
	}
	if c := do("POST", "example.com", "http", nil).Code; c != http.StatusForbidden {
		t.Error(c)
	}
	// the check answers only to who has the key
	r := httptest.NewRequest("GET", CheckPath, nil)
	r.Host = "example.com"
	r.Header.Set(checkHeader, "abc."+sign("wrong", "ask", "abc"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 || strings.Contains(w.Body.String(), "proof") {
		t.Error(w.Code, w.Body)
	}
}

func TestUnitQuotesPaths(t *testing.T) {
	u := unit("/home/alice b/50%/kedalio-core", `/home/alice b/da"ta$x`)
	if !strings.Contains(u, `ExecStart="/home/alice b/50%%/kedalio-core" online serve -data "/home/alice b/da\"ta$$x"`) {
		t.Fatal(u)
	}
	if p := plist("/a&b", "/c<d", "/log"); !strings.Contains(p, "<string>/a&amp;b</string>") || !strings.Contains(p, "<string>/c&lt;d</string>") {
		t.Fatal(p)
	}
}

func TestServiceStartsAndLeavesNothing(t *testing.T) {
	for _, goos := range []string{"linux", "darwin"} {
		home := t.TempDir()
		run, asked := scripted(t, nil, nil)
		s := Service{GOOS: goos, Home: home, UID: 1000, Run: run}
		if err := s.Start(t.Context(), "/bin/kedalio-core", "/data"); err != nil {
			t.Fatal(err)
		}
		if st, err := os.Stat(s.path()); err != nil || st.Mode().Perm() != 0o600 {
			t.Fatal(st, err)
		}
		// a second memory neither takes its place nor closes it
		if err := s.Start(t.Context(), "/bin/kedalio-core", "/data2"); !errors.Is(err, ErrOtherMemory) {
			t.Fatal(err)
		}
		if err := s.Stop(t.Context(), "/data2"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(s.path()); err != nil {
			t.Fatal("another memory's service is gone", err)
		}
		if err := s.Stop(t.Context(), "/data"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(s.path()); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("the file is still there")
		}
		n := len(*asked)
		if err := s.Stop(t.Context(), "/data"); err != nil || len(*asked) != n {
			t.Fatal("a second stop did something", err)
		}
	}
	if err := (Service{GOOS: "windows"}).Start(t.Context(), "", ""); !errors.Is(err, ErrNoService) {
		t.Fatal(err)
	}
}

func TestStayOnlyWhenNeeded(t *testing.T) {
	const ask = "show-user 1000 -p Linger --value"
	run, asked := scripted(t, map[string]string{ask: "yes\n"}, nil)
	if changed, err := (Service{GOOS: "linux", UID: 1000, Run: run}).Stay(t.Context()); changed || err != nil || len(*asked) != 1 {
		t.Fatal(changed, err, *asked)
	}
	run, _ = scripted(t, map[string]string{ask: "no\n"}, nil)
	if changed, err := (Service{GOOS: "linux", UID: 1000, Run: run}).Stay(t.Context()); !changed || err != nil {
		t.Fatal(changed, err)
	}
	run, _ = scripted(t, nil, map[string]error{"enable-linger 1000": errors.New("not allowed")})
	if changed, err := (Service{GOOS: "linux", UID: 1000, Run: run}).Stay(t.Context()); changed || err == nil {
		t.Fatal(changed, err)
	}
}

func TestSettingsArePrivate(t *testing.T) {
	dir := t.TempDir()
	s := Settings{Address: "https://example.com"}
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil || got.Key == "" || got != s {
		t.Fatalf("%+v %v", got, err)
	}
	if st, _ := os.Stat(filepath.Join(dir, File)); st.Mode().Perm() != 0o600 {
		t.Fatal(st.Mode())
	}
}

// memoryAt makes a real instance with a page in it.
func memoryAt(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ctx, stop := context.WithCancel(t.Context())
	i, err := instance.Options{Data: dir, Token: strings.Repeat("t", 32), Language: "English", Zone: "UTC"}.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.DB.ExecContext(ctx, "create table extra_of_a_later_version (x); insert into extra_of_a_later_version values (1), (2)"); err != nil {
		t.Fatal(err)
	}
	stop()
	i.Close()
	return dir
}

func TestCarry(t *testing.T) {
	from := memoryAt(t)
	(&Settings{Address: "https://example.com"}).Save(from)
	var pkg bytes.Buffer
	m, err := Pack(t.Context(), from, "test", &pkg)
	if err != nil {
		t.Fatal(err)
	}
	if m.Rows["extra_of_a_later_version"] != 2 || m.Address != "https://example.com" {
		t.Fatalf("%+v", m)
	}
	if left, _ := filepath.Glob(filepath.Join(from, ".pack-*")); len(left) != 0 {
		t.Fatal("left behind:", left)
	}

	to := filepath.Join(t.TempDir(), "new")
	if _, err := Unpack(t.Context(), bytes.NewReader(pkg.Bytes()), to); err != nil {
		t.Fatal(err)
	}
	// the very same key and rows, and it starts
	a, _ := os.ReadFile(filepath.Join(from, "kek"))
	b, _ := os.ReadFile(filepath.Join(to, "kek"))
	if !bytes.Equal(a, b) {
		t.Fatal("the key differs")
	}
	if s, _ := Load(to); s.Address != "https://example.com" || s.Open {
		t.Fatalf("%+v", s)
	}
	ctx, stop := context.WithCancel(t.Context())
	i, err := instance.Options{Data: to, Token: strings.Repeat("t", 32)}.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	i.Close()

	if _, err := Unpack(t.Context(), bytes.NewReader(pkg.Bytes()), to); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("wrote over a memory: %v", err)
	}
	// what an old database left behind would be played into the new one: it stays where it is, and nothing is put beside it
	for _, name := range []string{"core.db-wal", "core.db-shm", "core.db-journal"} {
		if !strings.Contains(ErrNotEmpty.Error(), name) {
			t.Errorf("the refusal does not name %s", name)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Unpack(t.Context(), bytes.NewReader(pkg.Bytes()), dir); !errors.Is(err, ErrNotEmpty) {
			t.Errorf("unpacked beside %s: %v", name, err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Errorf("beside %s: %v", name, left)
		}
	}
	// the memory is counted where it stays, not only where it was unpacked
	dir := t.TempDir()
	placed = func() {
		os.WriteFile(filepath.Join(dir, "core.db-wal"), bytes.Repeat([]byte("old"), 4096), 0o600)
		os.Truncate(filepath.Join(dir, "core.db"), 5000)
	}
	_, err = Unpack(t.Context(), bytes.NewReader(pkg.Bytes()), dir)
	placed = func() {}
	if err == nil || !strings.Contains(err.Error(), "keep the old one") {
		t.Errorf("a copy that does not open is said whole: %v", err)
	}
	// stopped by hand once the files have their names: the count still ends
	dir = t.TempDir()
	ctx, stop = context.WithCancel(t.Context())
	placed = stop
	_, err = Unpack(ctx, bytes.NewReader(pkg.Bytes()), dir)
	placed = func() {}
	if err != nil {
		t.Errorf("a whole copy is said broken: %v", err)
	}
	// cut short, or changed on the way: nothing is left in the folder
	for name, bad := range map[string][]byte{"cut": pkg.Bytes()[:pkg.Len()/2], "changed": flip(pkg.Bytes())} {
		dir := t.TempDir()
		if _, err := Unpack(t.Context(), bytes.NewReader(bad), dir); err == nil {
			t.Errorf("%s: passed", name)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: left %v", name, left)
		}
	}
	// a name that is a path
	var evil bytes.Buffer
	w := tar.NewWriter(&evil)
	w.WriteHeader(&tar.Header{Name: "../../kek", Size: 1, Mode: 0o600})
	w.Write([]byte("x"))
	w.Close()
	if _, err := Unpack(t.Context(), &evil, t.TempDir()); err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Fatalf("got %v", err)
	}
}

func flip(b []byte) []byte {
	b = bytes.Clone(b)
	b[len(b)-4096] ^= 1
	return b
}
