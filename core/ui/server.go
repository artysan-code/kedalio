package ui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kedalio/core/ui/ai"
)

const (
	// keyLife is how long the launch key works, once.
	keyLife = 2 * time.Minute
	// csp is the content security policy of every answer: nothing but the page's own files, no inline script or style.
	csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; " +
		"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
)

// Options of the page's server.
type Options struct {
	Hub *Hub
	// Lang is the language of the page ("it", "en"); empty: the database's own.
	Lang string
	// Listen is a loopback address, "127.0.0.1:0" when empty: the system picks a free port.
	Listen string
	// AI holds the owner's model key and settings (ADR 0012); nil: a store that lives in memory for this run.
	AI *ai.Store
	// Memory names the memory the page reads, "data:<folder>" or "server:<address>": consent to send pages out is
	// given for one memory at a time.
	Memory string
}

// Server is the page's web server: loopback only, a secret per start, every screen a fixed read of the core (ADR 0010).
type Server struct {
	hub  *Hub
	lang string
	now  func() time.Time
	// titles of the pages, for the activity: read at most once a minute
	tmu      sync.Mutex
	titleMap map[string]string
	titleAt  time.Time
	ln       net.Listener
	srv      *http.Server
	host     string // the only Host header that is accepted, with its port

	ai     *ai.Store
	memory string
	ans    answerState

	session string // the secret in the path of every screen: /s/<session>/
	base    string // "/s/" + session, the front of every link the page makes

	mu       sync.Mutex
	key      string // the launch key, until used or expired
	keyUntil time.Time
	launch   string // the launch file, until the key is spent
}

func secret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("no randomness: " + err.Error()) // never continue with a guessable secret
	}
	return hex.EncodeToString(b)
}

// New listens on loopback and makes the secrets. Nothing is served until Serve.
func New(o Options) (*Server, error) {
	addr := o.Listen
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("-listen %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, errors.New("-listen must be a loopback address (127.0.0.1, [::1] or localhost): the page is for this computer only")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	// a name is not an address: whatever it resolved to must be loopback
	if ta, ok := ln.Addr().(*net.TCPAddr); !ok || !ta.IP.IsLoopback() {
		ln.Close()
		return nil, errors.New("-listen resolved to an address that is not loopback: the page is for this computer only")
	}
	store := o.AI
	if store == nil {
		store = ai.OpenStore(nil, "", "", "")
	}
	s := &Server{ai: store, memory: o.Memory, hub: o.Hub, lang: codeOf(o.Lang), now: time.Now, ln: ln, key: secret(), keyUntil: time.Now().Add(keyLife), session: secret(), host: ln.Addr().String()}
	s.base = "/s/" + s.session
	if host == "localhost" {
		s.host = net.JoinHostPort("localhost", portOf(ln.Addr()))
	}
	s.srv = &http.Server{Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute,
		WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10}
	if o.Hub != nil {
		o.Hub.SetRedirect("http://" + s.host + "/oauth/callback")
	}
	return s, nil
}

func portOf(a net.Addr) string { _, p, _ := net.SplitHostPort(a.String()); return p }

// Addr is host:port the page listens on.
func (s *Server) Addr() string { return s.host }

// Base is the front of every address of the screens, the session secret included.
func (s *Server) Base() string { return s.base }

// LaunchFile writes the file that opens the page: a form with the launch key that posts itself to /enter. It is mode
// 0600 in a folder only this user reads, so the key is never in a command line or a process list. dir is where it goes;
// empty: $XDG_RUNTIME_DIR, else the user's cache folder.
func (s *Server) LaunchFile(dir string) (string, error) {
	if dir == "" {
		dir = os.Getenv("XDG_RUNTIME_DIR")
	}
	if dir == "" {
		c, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("no folder for the launch file: %w", err)
		}
		dir = filepath.Join(c, "kedalio")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		os.Chmod(dir, 0o700) // MkdirAll leaves the mode of a folder that was there

	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(filepath.Join(dir, "page-"+secret()[:12]+".html"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	// the key is hex: nothing in it needs escaping
	fmt.Fprintf(f, `<!doctype html><meta charset="utf-8"><title>Kedalio</title><form id="f" method="post" action="http://%s/enter">`+
		`<input type="hidden" name="k" value="%s"><button>Open Kedalio</button></form><script>document.getElementById("f").submit()</script>`,
		s.host, s.key)
	s.launch = f.Name()
	// a key nobody used is dead after keyLife: the file that holds it goes too
	time.AfterFunc(keyLife, s.dropLaunch)
	return s.launch, nil
}

func (s *Server) dropLaunch() {
	s.mu.Lock()
	p := s.launch
	s.launch = ""
	s.mu.Unlock()
	if p != "" {
		os.Remove(p)
	}
}

// Handler is the page's handler, for tests.
func (s *Server) Handler() http.Handler { return s.srv.Handler }

// Serve answers until ctx ends, then stops the server (the caller closes the hub).
func (s *Server) Serve(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		s.srv.Shutdown(sh)
	}()
	defer s.dropLaunch()
	err := s.srv.Serve(s.ln)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// guard is every layer that applies to every request, before any screen runs.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), clipboard-read=(), clipboard-write=()")

		// DNS rebinding: a name that points at loopback still carries its own name in Host.
		if r.Host != s.host {
			deny(w, http.StatusForbidden)
			return
		}
		launch := r.Method == http.MethodPost && r.URL.Path == "/enter"
		callback := r.Method == http.MethodGet && r.URL.Path == "/oauth/callback"
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		case http.MethodPost:
			if !launch && !strings.HasSuffix(r.URL.Path, "/signin") && !s.aiRoute(r.URL.Path) {
				deny(w, http.StatusMethodNotAllowed)
				return
			}
		default: // OPTIONS and CORS preflights included
			deny(w, http.StatusMethodNotAllowed)
			return
		}
		// The launch form comes from a file and the sign-in comes back from the server's page: both are cross-site by
		// nature and are guarded by their own one-time secret (the key, the state). Everything else must come from this
		// page; a POST must say so.
		if !launch && !callback && !s.sameOrigin(r) {
			deny(w, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin is whether a request comes from this page. A GET that says nothing about where it comes from (a typed
// address, a script on the command line) passes this layer and meets the secret path; a POST must say.
func (s *Server) sameOrigin(r *http.Request) bool {
	// The first address after the launch form is a navigation that began in a file: the browser calls it cross-site all
	// along its redirects. A top-level navigation by GET changes nothing and its answer cannot be read by the page it
	// came from, so it needs only the secret path; what a page of another origin could do with it (fetch, embed, load
	// as a script or image) is still refused.
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.Header.Get("Sec-Fetch-Mode") == "navigate" &&
		r.Header.Get("Sec-Fetch-Dest") == "document" && r.Header.Get("Origin") == "" {
		return true
	}
	// Fetch Metadata is set by the browser itself and cannot be forged by a page, so it decides when it is there. Origin
	// is not used then: after a redirect that began in a file the browser sends "null" on a same-origin POST.
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin" || (site == "none" && r.Method != http.MethodPost)
	}
	// An older browser, or a script: it must say it is this page for a POST, and may say nothing for a GET.
	origin := r.Header.Get("Origin")
	if r.Method == http.MethodPost {
		return origin == "http://"+s.host
	}
	return origin == "" || origin == "http://"+s.host
}

// aiRoute is whether p is exactly one of the two POST routes of the model, under the secret path: matched whole, not by
// suffix.
func (s *Server) aiRoute(p string) bool {
	return p == s.base+"/ai/settings" || p == s.base+"/ai/answer"
}

func deny(w http.ResponseWriter, code int) {
	http.Error(w, http.StatusText(code), code)
}

// routes: the two public doors, then the screens under the secret path.
func (s *Server) routes() http.Handler {
	screens := s.screens()
	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case r.Method == http.MethodPost && p == "/enter":
			s.enter(w, r)
		case p == "/oauth/callback":
			s.callback(w, r)
		case s.underBase(p):
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(p, s.base)
			if r2.URL.Path == "" {
				r2.URL.Path = "/"
			}
			screens.ServeHTTP(w, r2)
		default:
			deny(w, http.StatusNotFound)
		}
	})
	return s.guard(root)
}

// underBase is whether p is the secret path or below it. The secret is compared in constant time as a whole.
func (s *Server) underBase(p string) bool {
	if len(p) < len(s.base) || subtle.ConstantTimeCompare([]byte(p[:len(s.base)]), []byte(s.base)) != 1 {
		return false
	}
	return len(p) == len(s.base) || p[len(s.base)] == '/'
}

// enter trades the launch key (in the body of the form the launch file posts) for the way in, once.
func (s *Server) enter(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	var k string
	if r.ParseForm() == nil {
		k = r.PostForm.Get("k")
	}
	s.mu.Lock()
	ok := s.key != "" && time.Now().Before(s.keyUntil) && subtle.ConstantTimeCompare([]byte(k), []byte(s.key)) == 1
	if ok {
		s.key = "" // spent: a second use, a copy of the launch file, finds nothing. A wrong key spends nothing.
	}
	s.mu.Unlock()
	if ok {
		s.dropLaunch()
	}
	if !ok {
		http.Error(w, "This address was already used or has expired. Start kedalio-core ui again.", http.StatusForbidden)
		return
	}
	http.Redirect(w, r, s.base+"/", http.StatusSeeOther)
}

// callback is where the server's sign-in page sends the owner's browser back to. It answers only a sign-in that is
// waiting for exactly this state, and shows neither the code nor the state.
func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	code := q.Get("code")
	refused := q.Get("error") != ""
	if refused {
		code = "" // the owner said no, or the server did: the connection fails with its own words
	}
	if s.hub == nil || !s.hub.Callback(q.Get("state"), code, q.Get("iss")) {
		http.Error(w, "No sign-in is waiting for this.", http.StatusBadRequest)
		return
	}
	if refused {
		http.Error(w, "The sign-in was refused. You can close this tab; the Kedalio page says what to do.", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, "<!doctype html><meta charset=utf-8><title>Kedalio</title><p>Signed in. You can close this tab now: the Kedalio page you started from, in your other tab or window, goes on by itself in a few seconds. If it does not, reload it.")
}
