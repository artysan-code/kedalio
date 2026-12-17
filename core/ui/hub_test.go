package ui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
)

func serverHub(t *testing.T, host string) *Hub {
	t.Helper()
	h, err := NewServerHub("http://"+host, "", "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// A callback with another state, no state or none waiting changes nothing: it cannot end or finish a sign-in.
func TestCallbackNeedsTheExactState(t *testing.T) {
	h := serverHub(t, "127.0.0.1:9")
	done := make(chan *auth.AuthorizationResult, 1)
	go func() {
		r, err := h.fetchCode(context.Background(), &auth.AuthorizationArgs{URL: "http://127.0.0.1:9/oauth/authorize?state=right&client_id=x"})
		if err != nil {
			t.Error(err)
		}
		done <- r
	}()
	for i := 0; i < 100 && h.Snapshot().State != SigningIn; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if h.Snapshot().State != SigningIn {
		t.Fatal("no sign-in is waiting")
	}
	for _, st := range []string{"", "wrong", "righ", "right2", strings.ToUpper("right")} {
		if h.Callback(st, "evil", "") {
			t.Errorf("state %q accepted", st)
		}
	}
	select {
	case <-done:
		t.Fatal("a forged callback ended the sign-in")
	default:
	}
	if !h.Callback("right", "thecode", "iss") {
		t.Fatal("the right state was refused")
	}
	if r := <-done; r.Code != "thecode" || r.State != "right" {
		t.Errorf("%+v", r)
	}
	if h.Callback("right", "again", "") {
		t.Error("a state works twice")
	}
}

// The sign-in address comes from the server's metadata: only its own host, over https (or loopback http).
func TestSignInAddressMustBeTheServers(t *testing.T) {
	h := serverHub(t, "127.0.0.1:9")
	for _, u := range []string{"http://127.0.0.1:10/oauth/authorize?state=s", "https://evil.example.com/authorize?state=s", "file:///etc/passwd",
		"javascript:alert(1)", "http://127.0.0.1:9/oauth/authorize", "http://user@evil.example.com:9/x?state=s", "ftp://127.0.0.1:9/x?state=s"} {
		if _, err := h.fetchCode(context.Background(), &auth.AuthorizationArgs{URL: u}); err == nil {
			t.Errorf("%q was offered to the browser", u)
		}
	}
	remote := serverHub(t, "localhost:9") // a remote one must be https
	if _, err := NewServerHub("http://k.example.com", "", "t", nil); err == nil {
		t.Error("a remote http server was accepted")
	}
	_ = remote
}

// After a first sign-in, an ended one is the owner's to restart: no window opens by itself, and the call fails at once.
func TestEndedSignInWaitsForTheClick(t *testing.T) {
	opened := 0
	h, _ := NewServerHub("http://127.0.0.1:9", "", "t", func(string) error { opened++; return nil })
	h.wasUp = true
	args := &auth.AuthorizationArgs{URL: "http://127.0.0.1:9/oauth/authorize?state=s"}
	if _, err := h.fetchCode(context.Background(), args); !errors.Is(err, ErrSignIn) {
		t.Fatalf("err = %v", err)
	}
	if opened != 0 || h.Snapshot().State != NeedsSignIn {
		t.Errorf("opened %d, state %v", opened, h.Snapshot().State)
	}
}

func TestSignInGivesUpAfterTwoPages(t *testing.T) {
	h := serverHub(t, "127.0.0.1:9")
	h.fetches = 2
	if _, err := h.fetchCode(context.Background(), &auth.AuthorizationArgs{URL: "http://127.0.0.1:9/a?state=s"}); err == nil {
		t.Error("a third sign-in page was opened for one connection")
	}
}

// The only way out of the page's server is one host; a redirect or a metadata address elsewhere is refused before a
// byte is sent, and the token goes only where it was meant.
func TestLockedToOneHost(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/bounce" {
			http.Redirect(w, r, "http://127.0.0.2:1/steal", http.StatusFound)
			return
		}
		w.Write([]byte(strings.Repeat("x", 100)))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	c := &http.Client{CheckRedirect: sameHostOnly, Transport: lockedTo{host: host, scheme: "http", token: "sekret"}}
	if _, err := c.Get(srv.URL + "/ok"); err != nil || gotAuth != "Bearer sekret" {
		t.Errorf("own host: %v %q", err, gotAuth)
	}
	if _, err := c.Get("http://127.0.0.2:1/x"); err == nil {
		t.Error("another host was reached")
	}
	if _, err := c.Get("https://" + host + "/ok"); err == nil {
		t.Error("the same host over another scheme was reached")
	}
	gotAuth = ""
	if _, err := c.Get(srv.URL + "/bounce"); err == nil {
		t.Error("a redirect to another host was followed")
	}
}

// ClientName carries the code of the start, so a program that registers under the same plain name is told apart.
func TestLaunchCodeIsMadeAtEveryStart(t *testing.T) {
	seen := map[string]bool{}
	for range 40 {
		c := launchCode()
		if len(c) != 4 || strings.ContainsAny(c, "01OIL") {
			t.Fatalf("code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 20 {
		t.Errorf("only %d different codes in 40 starts", len(seen))
	}
}

func TestRefusalWordsBecomeStates(t *testing.T) {
	cases := map[string]error{
		`{"errors":[{"field":"what","problem":"activity is the owner's reading, not for this client","fix":"x"}]}`: ErrNeedsFull,
		`{"errors":[{"field":"what","problem":"must be one of pages, health","fix":"x"}]}`:                         ErrTooOld,
	}
	for in, want := range cases {
		if err := refusalOf(in); !errors.Is(err, want) {
			t.Errorf("%s -> %v", in, err)
		}
	}
	var r *Refusal
	if err := refusalOf("plain words"); !errors.As(err, &r) || r.Message != "plain words" {
		t.Errorf("%v", err)
	}
}

// The callback answers a fixed text and, for a refusal, a different one; it needs no secret path and no origin.
func TestCallbackRoute(t *testing.T) {
	h := serverHub(t, "127.0.0.1:9")
	p := newPage(t, h)
	wait := func(state string) chan *auth.AuthorizationResult {
		ch := make(chan *auth.AuthorizationResult, 1)
		go func() {
			r, _ := h.fetchCode(context.Background(), &auth.AuthorizationArgs{URL: "http://127.0.0.1:9/a?state=" + state})
			ch <- r
		}()
		for i := 0; i < 100 && h.Snapshot().State != SigningIn; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		return ch
	}
	cross := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}
	if w := p.do("GET", "/oauth/callback?code=c&state=nope", cross, ""); w.Code != http.StatusBadRequest {
		t.Errorf("nothing waiting: %d", w.Code)
	}
	ch := wait("s1")
	if w := p.do("GET", "/oauth/callback?code=c&state=s1&iss=i", cross, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "s1") || strings.Contains(w.Body.String(), "code") {
		t.Errorf("a good callback: %d %q", w.Code, w.Body.String())
	}
	if r := <-ch; r == nil || r.Code != "c" {
		t.Errorf("%+v", r)
	}
	h.mu.Lock()
	h.state = Connecting
	h.mu.Unlock()
	ch = wait("s2")
	if w := p.do("GET", "/oauth/callback?error=access_denied&state=s2", cross, ""); w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "Signed in") {
		t.Errorf("a refusal: %d %q", w.Code, w.Body.String())
	}
	if r := <-ch; r == nil || r.Code != "" {
		t.Errorf("a refusal carried a code: %+v", r)
	}
	if w := p.do("POST", "/oauth/callback?code=c&state=s2", cross, ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
}

func TestOnReadyIsCalledWhenTheConnectionComesUp(t *testing.T) {
	r := startCore(t)
	called := make(chan struct{}, 2)
	h := &Hub{state: Connecting, dial: func(ctx context.Context, h *Hub) (Caller, error) { return r.c, nil }, OnReady: func() { called <- struct{}{} }}
	t.Cleanup(h.Close)
	h.Start(context.Background())
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("the terminal is not told that the sign-in worked")
	}
	if h.Snapshot().State != Ready {
		t.Error(h.Snapshot().State)
	}
}

func TestTheCallbackPageSaysHowToGoBack(t *testing.T) {
	h := serverHub(t, "127.0.0.1:9")
	p := newPage(t, h)
	ch := make(chan *auth.AuthorizationResult, 1)
	go func() {
		r, _ := h.fetchCode(context.Background(), &auth.AuthorizationArgs{URL: "http://127.0.0.1:9/a?state=s9"})
		ch <- r
	}()
	for i := 0; i < 100 && h.Snapshot().State != SigningIn; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	cross := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}
	w := p.do("GET", "/oauth/callback?code=c&state=s9", cross, "")
	if b := w.Body.String(); !strings.Contains(b, "goes on by itself") || !strings.Contains(b, "close this tab") || strings.Contains(b, "/s/") {
		t.Errorf("%q", b)
	}
	<-ch
}
