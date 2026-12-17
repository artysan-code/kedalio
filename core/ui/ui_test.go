package ui

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// fixtureHub is a hub already connected to a reader.
func fixtureHub(r *Reader) *Hub {
	return &Hub{state: Ready, reader: r, code: "TEST"}
}

// pageServer is the page's server over a running core, entered the way a browser would: the launch file, then its form.
type pageServer struct {
	*Server
	t    *testing.T
	base string
}

func newPage(t *testing.T, h *Hub) *pageServer {
	t.Helper()
	srv, err := New(Options{Hub: h})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.srv.Close(); srv.dropLaunch() })
	return &pageServer{Server: srv, t: t}
}

// do sends a request with the Host the page listens on.
func (p *pageServer) do(method, path string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	p.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = p.Addr()
	if body != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	p.Handler().ServeHTTP(w, r)
	return w
}

var keyRe = regexp.MustCompile(`name="k" value="([0-9a-f]+)"`)

// enter reads the launch file and posts its form, like the browser does, and keeps the base of the screens.
func (p *pageServer) enter() {
	p.t.Helper()
	f, err := p.LaunchFile(p.t.TempDir())
	if err != nil {
		p.t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	m := keyRe.FindSubmatch(b)
	if m == nil {
		p.t.Fatal("no key in the launch file")
	}
	w := p.do("POST", "/enter", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "null"}, "k="+string(m[1]))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != p.Base()+"/" {
		p.t.Fatalf("enter: %d %q", w.Code, w.Header().Get("Location"))
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		p.t.Error("the launch file is still there after the key was spent")
	}
	p.base = p.Base()
}

func (p *pageServer) get(path string) *httptest.ResponseRecorder {
	p.t.Helper()
	return p.do("GET", p.base+path, map[string]string{"Sec-Fetch-Site": "same-origin"}, "")
}

func TestLaunchKeyWorksOnce(t *testing.T) {
	p := newPage(t, fixtureHub(startCore(t)))
	f, err := p.LaunchFile(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(f); st.Mode().Perm() != 0o600 {
		t.Errorf("launch file mode %v", st.Mode().Perm())
	}
	b, _ := os.ReadFile(f)
	key := string(keyRe.FindSubmatch(b)[1])
	cross := map[string]string{"Sec-Fetch-Site": "cross-site"}
	if w := p.do("POST", "/enter", cross, "k=wrong"); w.Code != http.StatusForbidden {
		t.Errorf("a wrong key: %d", w.Code)
	}
	if w := p.do("POST", "/enter", cross, "k="+key); w.Code != http.StatusSeeOther {
		t.Errorf("the right key after a wrong one: %d (a wrong key must not spend it)", w.Code)
	}
	if w := p.do("POST", "/enter", cross, "k="+key); w.Code != http.StatusForbidden {
		t.Errorf("the key a second time: %d", w.Code)
	}
	if strings.Contains(p.Addr(), "0.0.0.0") || !strings.HasPrefix(p.Addr(), "127.0.0.1:") {
		t.Errorf("listens on %s", p.Addr())
	}
}

func TestLaunchKeyExpires(t *testing.T) {
	p := newPage(t, fixtureHub(startCore(t)))
	f, _ := p.LaunchFile(t.TempDir())
	b, _ := os.ReadFile(f)
	key := string(keyRe.FindSubmatch(b)[1])
	p.mu.Lock()
	p.keyUntil = time.Now().Add(-time.Second)
	p.mu.Unlock()
	if w := p.do("POST", "/enter", nil, "k="+key); w.Code != http.StatusForbidden {
		t.Errorf("an expired key: %d", w.Code)
	}
}

func TestNothingWithoutTheSecretPath(t *testing.T) {
	p := newPage(t, fixtureHub(startCore(t)))
	p.enter()
	for _, path := range []string{"/", "/search?q=garden", "/page?path=projects/garden.md", "/activity.fragment", "/static/app.js", "/static/ui.css",
		"/s/" + strings.Repeat("0", 64) + "/", "/s/", p.base[:len(p.base)-1] + "/", "/state.json"} {
		w := p.do("GET", path, map[string]string{"Sec-Fetch-Site": "same-origin"}, "")
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "Garden") {
			t.Errorf("GET %s without the secret: %d", path, w.Code)
		}
	}
	if w := p.get("/"); w.Code != 200 || !strings.Contains(w.Body.String(), `class="hits"`) && !strings.Contains(w.Body.String(), `id="q"`) {
		t.Errorf("with the secret: %d", w.Code)
	}
}

func TestHostAndOriginChecks(t *testing.T) {
	p := newPage(t, fixtureHub(startCore(t)))
	p.enter()
	same := map[string]string{"Sec-Fetch-Site": "same-origin"}
	// DNS rebinding: the right path, another name
	r := httptest.NewRequest("GET", p.base+"/", nil)
	r.Host = "evil.example.com:" + strings.Split(p.Addr(), ":")[1]
	for _, host := range []string{r.Host, "localhost:" + strings.Split(p.Addr(), ":")[1], "127.0.0.1", ""} {
		r.Host = host
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("Host %q: %d", host, w.Code)
		}
	}
	for name, hdr := range map[string]map[string]string{
		"cross-site":   {"Sec-Fetch-Site": "cross-site"},
		"same-site":    {"Sec-Fetch-Site": "same-site"},
		"other origin": {"Origin": "http://127.0.0.1:1"},
		"null origin":  {"Origin": "null"},
	} {
		if w := p.do("GET", p.base+"/", hdr, ""); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	// the first navigation after the launch form is cross-site by the browser's own count, and is let in; a fetch, an
	// image, a script or an iframe of another origin is not
	nav := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}
	if w := p.do("GET", p.base+"/", nav, ""); w.Code != http.StatusOK {
		t.Errorf("a top-level navigation from a file: %d", w.Code)
	}
	for _, dest := range []string{"iframe", "script", "image", "style", "empty", "embed"} {
		if w := p.do("GET", p.base+"/", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": dest}, ""); w.Code != http.StatusForbidden {
			t.Errorf("cross-site %s: %d", dest, w.Code)
		}
	}
	if w := p.do("GET", p.base+"/", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe"}, ""); w.Code != http.StatusForbidden {
		t.Errorf("a cross-site navigation of a frame: %d", w.Code)
	}
	// after a redirect that began in a file, Chrome sends Origin "null" on a same-origin POST: Fetch Metadata decides
	if w := p.do("POST", p.base+"/signin", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "null"}, ""); w.Code != http.StatusSeeOther {
		t.Errorf("a same-origin POST with a null Origin: %d", w.Code)
	}
	if w := p.do("POST", p.base+"/signin", map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "http://" + p.Addr()}, ""); w.Code != http.StatusForbidden {
		t.Errorf("a same-site POST that claims our Origin: %d", w.Code)
	}
	// a POST that says nothing of where it comes from is refused; one from this page passes
	if w := p.do("POST", p.base+"/signin", nil, ""); w.Code != http.StatusForbidden {
		t.Errorf("a POST with no origin: %d", w.Code)
	}
	if w := p.do("POST", p.base+"/signin", same, ""); w.Code != http.StatusSeeOther {
		t.Errorf("the sign-in button: %d", w.Code)
	}
	for _, m := range []string{"OPTIONS", "PUT", "DELETE", "PATCH"} {
		w := p.do(m, p.base+"/", same, "")
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: %d", m, w.Code)
		}
	}
	if w := p.do("POST", p.base+"/search", same, ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST to a screen: %d", w.Code)
	}
	if w := p.do("POST", "/enter", nil, "k=x"); w.Header().Get("Set-Cookie") != "" {
		t.Error("no cookie is ever set")
	}
}

func TestHeadersOnEveryAnswer(t *testing.T) {
	p := newPage(t, fixtureHub(startCore(t)))
	p.enter()
	for _, w := range []*httptest.ResponseRecorder{p.get("/"), p.get("/static/ui.css"), p.get("/nope"), p.do("GET", "/", nil, "")} {
		h := w.Header()
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "script-src 'self'", "style-src 'self'", "frame-ancestors 'none'", "base-uri 'none'", "form-action 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("CSP lacks %q: %s", want, csp)
			}
		}
		if strings.Contains(csp, "unsafe") || strings.Contains(csp, "http") || strings.Contains(csp, "*") {
			t.Errorf("CSP too wide: %s", csp)
		}
		for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "Cache-Control": "no-store",
			"Cross-Origin-Resource-Policy": "same-origin", "X-Frame-Options": "DENY"} {
			if h.Get(k) != v {
				t.Errorf("%s = %q", k, h.Get(k))
			}
		}
	}
}

func TestNoInlineScriptOrStyleInAnyScreen(t *testing.T) {
	p := newPage(t, fixtureHub(startCore(t)))
	p.enter()
	inline := regexp.MustCompile(`(?is)\sstyle=|<style|\son[a-z]+=`)
	scripts := regexp.MustCompile(`(?is)<script[^>]*>`)
	for _, path := range []string{"/", "/search?q=garden", "/page?path=projects/garden.md", "/neighbors?path=projects/garden.md", "/due", "/unanswered", "/activity"} {
		b := p.get(path).Body.String()
		if m := inline.FindString(b); m != "" {
			t.Errorf("%s has inline code: %q", path, m)
		}
		for _, m := range scripts.FindAllString(b, -1) {
			if !strings.Contains(m, " src=") {
				t.Errorf("%s has an inline script: %q", path, m)
			}
		}
	}
}

func TestPageTextIsEscapedAndLinksResolve(t *testing.T) {
	p := newPage(t, fixtureHub(startCore(t)))
	p.enter()
	w := p.get("/page?path=" + url.QueryEscape("projects/garden.md"))
	body := w.Body.String()
	if strings.Contains(body, "<script>alert") || !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("the page's text is not escaped:\n%s", body)
	}
	if !strings.Contains(body, `href="`+p.base+`/page?path=projects%2Fshed.md"`) {
		t.Errorf("a [[link]] to a page the core listed is not a link:\n%s", body)
	}
	if strings.Contains(body, "href=\"/s/") && strings.Contains(body, ">nowhere</a>") {
		t.Error("a [[link]] to no page became a link")
	}
	if !strings.Contains(strings.ToLower(body), "nowhere") {
		t.Error("an unresolved link is not shown")
	}
	if !strings.Contains(body, `id="authors"`) {
		t.Error("no authors section")
	}
	if w := p.get("/page?path=" + url.QueryEscape("projects/none.md")); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `data-state="not-found"`) {
		t.Errorf("a page that does not exist: %d", w.Code)
	}
}

// every link the page makes must lead to a screen that answers: the hrefs are followed, not only looked at
func TestEveryLinkIsFollowable(t *testing.T) {
	p := newPage(t, fixtureHub(startCore(t)))
	p.enter()
	hrefRe := regexp.MustCompile(`href="(/s/[^"]+)"`)
	seen := map[string]bool{}
	todo := []string{p.base + "/", p.base + "/search?q=beans", p.base + "/page?path=projects%2Fgarden.md"}
	for len(todo) > 0 && len(seen) < 60 {
		u := todo[0]
		todo = todo[1:]
		if seen[u] {
			continue
		}
		seen[u] = true
		w := p.do("GET", u, map[string]string{"Sec-Fetch-Site": "same-origin"}, "")
		if w.Code != http.StatusOK {
			t.Errorf("GET %s: %d", u, w.Code)
			continue
		}
		for _, m := range hrefRe.FindAllStringSubmatch(w.Body.String(), -1) {
			todo = append(todo, strings.ReplaceAll(m[1], "&amp;", "&"))
		}
	}
	for _, want := range []string{"/page?path=projects%2Fshed.md", "/neighbors?path=projects%2Fgarden.md", "/neighbors.json?path=projects%2Fgarden.md"} {
		reached := false
		for u := range seen {
			reached = reached || strings.EqualFold(u, p.base+want) // the template writes %2f, the core's own %2F
		}
		if !reached {
			t.Errorf("never reached %s", want)
		}
	}
}

func TestHostileTitleAndPathAreText(t *testing.T) {
	r := startCore(t)
	zero := 0
	if _, err := r.c.Call(context.Background(), "memory_write", map[string]any{"op": "write", "path": "projects/x.md", "base_rev": &zero,
		"body": "# <img src=x onerror=alert(1)>\n\ntext\n"}); err != nil {
		t.Fatal(err)
	}
	p := newPage(t, fixtureHub(r))
	p.enter()
	for _, path := range []string{"/", "/search?q=text", "/page?path=projects/x.md"} {
		if b := p.get(path).Body.String(); strings.Contains(b, "<img src=x") {
			t.Errorf("%s: markup from a title reached the page", path)
		}
	}
}

func TestSearchNeighborsDue(t *testing.T) {
	p := newPage(t, fixtureHub(startCore(t)))
	p.enter()
	if w := p.get("/static/"); w.Code != http.StatusNotFound {
		t.Errorf("a listing of the static files: %d", w.Code)
	}
	if b := p.get("/search?q=beans").Body.String(); !strings.Contains(b, "projects%2fgarden.md") || !strings.Contains(b, `data-state="ready"`) {
		t.Errorf("search:\n%s", b)
	}
	if b := p.get("/search?q=zzzzqqqq").Body.String(); !strings.Contains(b, `data-state="empty"`) {
		t.Errorf("an empty search:\n%s", b)
	}
	if b := p.get("/search").Body.String(); !strings.Contains(b, `data-state="empty"`) {
		t.Error("no query is the empty state")
	}
	n := p.get("/neighbors?path=projects/garden.md").Body.String()
	if !strings.Contains(n, "projects%2fshed.md") || !strings.Contains(strings.ToLower(n), "nowhere") || !strings.Contains(n, "<svg") {
		t.Errorf("neighbours:\n%s", n)
	}
	if b := p.get("/neighbors.json?path=projects/garden.md").Body.String(); !strings.Contains(b, `"out"`) || !strings.Contains(b, `"status":"ready"`) {
		t.Errorf("neighbours json: %s", b)
	}
	if b := p.get("/due").Body.String(); !strings.Contains(b, `data-state="empty"`) {
		t.Errorf("due on a fresh memory:\n%s", b)
	}
}

func TestStatesOfTheLogScreens(t *testing.T) {
	// the in-process core is the owner's full local client: the log screens answer (empty or not), never an error
	p := newPage(t, fixtureHub(startCore(t)))
	p.enter()
	for _, path := range []string{"/unanswered", "/activity"} {
		b := p.get(path).Body.String()
		if !strings.Contains(b, `data-state="ready"`) && !strings.Contains(b, `data-state="empty"`) {
			t.Errorf("%s:\n%s", path, b)
		}
	}
	if b := p.get("/activity.fragment").Body.String(); !strings.Contains(b, `data-status="`) {
		t.Errorf("activity json: %s", b)
	}
}

func TestStatesWhenNotReady(t *testing.T) {
	for st, want := range map[State]string{Connecting: "connecting", SigningIn: "signing-in", NeedsSignIn: "needs-sign-in", Failed: "failed"} {
		h := &Hub{state: st, err: errors.New("boom"), authURL: "https://srv.example.com/oauth/authorize?state=x", code: "AB12"}
		p := newPage(t, h)
		p.enter()
		b := p.get("/search?q=a").Body.String()
		if !strings.Contains(b, `data-state="`+want+`"`) {
			t.Errorf("%v: %s", st, b)
		}
		if (st == Connecting || st == SigningIn) != strings.Contains(b, `http-equiv="refresh"`) {
			t.Errorf("%v: refresh only while waiting", st)
		}
		if (st == NeedsSignIn || st == Failed) != strings.Contains(b, `action="`+p.base+`/signin"`) {
			t.Errorf("%v: the sign-in button belongs to the states that can start a sign-in", st)
		}
		if st == SigningIn && !strings.Contains(b, "Kedalio page AB12") {
			t.Errorf("the sign-in code is not on the page: %s", b)
		}
	}
}

func TestOldCoreIsAStateNotAnError(t *testing.T) {
	r := startCore(t)
	r.Caps = Caps{} // a core before 1.8.0 offers none of these
	p := newPage(t, fixtureHub(r))
	p.enter()
	for _, path := range []string{"/due", "/unanswered", "/activity"} {
		if b := p.get(path).Body.String(); !strings.Contains(b, `data-state="too-old"`) {
			t.Errorf("%s:\n%s", path, b)
		}
	}
	if b := p.get("/page?path=projects/garden.md").Body.String(); !strings.Contains(b, `id="authors" class="front" data-state="too-old"`) {
		t.Errorf("the page of an old core still shows, without authors:\n%s", b)
	}
}

func TestCapsFromTheRealToolList(t *testing.T) {
	r := startCore(t)
	if c := r.Caps; !c.Due || !c.Activity || !c.Unanswered || !c.Authors {
		t.Errorf("caps of a current core: %+v", c)
	}
}

func TestOnlyReadCallsAreMade(t *testing.T) {
	r := startCore(t)
	rec := &recorder{Caller: r.c}
	r.c = rec
	p := newPage(t, fixtureHub(r))
	p.enter()
	for _, path := range []string{"/", "/search?q=beans", "/page?path=projects/garden.md", "/neighbors?path=projects/garden.md", "/due", "/unanswered", "/activity", "/activity.fragment",
		"/search?q=" + url.QueryEscape("x\"}, \"op\":\"write"), "/page?path=" + url.QueryEscape("../../etc/passwd")} {
		p.get(path)
	}
	if len(rec.tools) == 0 {
		t.Fatal("nothing was called")
	}
	for _, c := range rec.tools {
		switch c {
		case "memory_recall", "memory_read", "memory_list":
		default:
			t.Errorf("the page called %s", c)
		}
	}
	for _, a := range rec.args {
		if strings.Contains(a, `"op":"write"`) || strings.Contains(a, `"op": "write"`) {
			t.Errorf("browser input reached the arguments of a call: %s", a)
		}
	}
}

type recorder struct {
	Caller
	tools, args []string
}

func (r *recorder) Call(ctx context.Context, tool string, args any) (json.RawMessage, error) {
	r.tools = append(r.tools, tool)
	b, _ := jsonMarshal(args)
	r.args = append(r.args, string(b))
	return r.Caller.Call(ctx, tool, args)
}

func TestListenRefusesNonLoopback(t *testing.T) {
	for _, a := range []string{"0.0.0.0:0", ":0", "192.168.1.5:0", "example.com:80", "[::]:0"} {
		if _, err := New(Options{Listen: a}); err == nil {
			t.Errorf("-listen %s was accepted", a)
		}
	}
	for _, a := range []string{"127.0.0.1:0", "[::1]:0", "localhost:0"} {
		s, err := New(Options{Listen: a})
		if err != nil {
			t.Logf("-listen %s: %v (no such interface here?)", a, err)
			continue
		}
		s.srv.Close()
	}
}

func TestServerURL(t *testing.T) {
	for in, want := range map[string]string{"https://k.example.com": "https://k.example.com/mcp", "https://k.example.com/": "https://k.example.com/mcp",
		"https://k.example.com/mcp": "https://k.example.com/mcp", "http://127.0.0.1:8080": "http://127.0.0.1:8080/mcp", "http://localhost:8080/": "http://localhost:8080/mcp"} {
		if got, err := ServerURL(in); err != nil || got != want {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"http://k.example.com", "http://192.168.1.2", "ftp://x.example.com", "https://u:p@k.example.com", "https://k.example.com/?x=1",
		"https://k.example.com/#f", "k.example.com", "", "https://", "file:///etc/passwd", "javascript:alert(1)"} {
		if got, err := ServerURL(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

func TestChildEnvIsAnAllowList(t *testing.T) {
	got := childEnv([]string{"PATH=/bin", "KEDALIO_CORE_TOKEN=x", "KEDALIO_UPKEEP_TOKEN=x", "BACKUP_S3_SECRET_KEY=x", "BACKUP_S3_ACCESS_KEY=x",
		"KEDALIO_RECOVERY_CODE=x", "KEDALIO_CORE_DATA=/d", "HOME=/h", "AWS_SECRET_ACCESS_KEY=x", "GITHUB_TOKEN=x", "TESTTOK=x", "XDG_DATA_HOME=/x", "LC_ALL=C"})
	if strings.Join(got, " ") != "PATH=/bin KEDALIO_CORE_DATA=/d HOME=/h XDG_DATA_HOME=/x LC_ALL=C" {
		t.Errorf("%v", got)
	}
}

func TestCheckPathRefusesJunk(t *testing.T) {
	r := startCore(t)
	for _, p := range []string{"", strings.Repeat("a", 301), "a\x00b", "a\nb"} {
		if _, err := r.Page(context.Background(), p); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
	if _, err := r.Search(context.Background(), strings.Repeat("a", 301), 5); err == nil {
		t.Error("a 301-character query accepted")
	}
}

func TestMaskErr(t *testing.T) {
	if got := maskErr(newLoc("en", time.Now()), errors.New("failed: Authorization: Bearer abc.def.ghi\nmore")); strings.Contains(got, "abc") {
		t.Errorf("%q", got)
	}
	if got := maskErr(newLoc("en", time.Now()), errors.New(strings.Repeat("x", 1000))); len(got) > 310 {
		t.Errorf("not cut: %d", len(got))
	}
}

var _ = io.EOF

// The sign-in address is in the page twice, as a link and as plain text to copy; in the HTML source its & are &amp;
// (as they must be), and what a browser shows and a copy gives is the address as it is.
func TestSignInAddressIsCopyableAsIs(t *testing.T) {
	addr := "https://srv.example.com/oauth/authorize?client_id=c1&code_challenge=x&state=s1"
	h := &Hub{state: SigningIn, authURL: addr, code: "AB12"}
	p := newPage(t, h)
	p.enter()
	b := p.get("/").Body.String()
	if !strings.Contains(b, `href="https://srv.example.com/oauth/authorize?client_id=c1&amp;code_challenge=x&amp;state=s1"`) {
		t.Errorf("the link does not carry the address:\n%s", b)
	}
	if n := strings.Count(html.UnescapeString(b), addr); n != 2 {
		t.Errorf("the address, as a browser reads it, appears %d times, want 2 (link and text)", n)
	}
}
