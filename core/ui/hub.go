package ui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// State is where the connection to the core stands, what every screen's frame shows (docs/ui-states.md).
type State int

const (
	Connecting  State = iota // the core is starting, or the server is being reached
	SigningIn                // waiting for the owner in the system browser
	NeedsSignIn              // the sign-in ended or was never finished: a button starts it again
	Ready
	Failed // the core did not start or the server cannot be reached
)

func (s State) String() string {
	return [...]string{"connecting", "signing-in", "needs-sign-in", "ready", "failed"}[s]
}

// signInWait is how long a sign-in may stay open in the owner's browser.
const signInWait = 5 * time.Minute

// Hub holds the connection of the page to its core and what the owner can do about it.
type Hub struct {
	version string
	// dial makes the connection; remote ones go through the hub's sign-in.
	dial func(ctx context.Context, h *Hub) (Caller, error)
	// open shows an address in the system browser.
	open func(string) error
	// OnReady is called, once per connection that comes up, in its own goroutine: the command says in the terminal that
	// the sign-in worked.
	OnReady func()
	// redirect is the callback the sign-in comes back to, on the page's own listener.
	redirect string
	remote   bool
	// endpointHost is the only host the page talks to when it is connected to a server.
	endpointHost, endpointScheme string
	// code is made at every start and is in the name the page registers under, so the owner can tell its consent page
	// from one a local program asked for under the same name.
	code string

	mu      sync.Mutex
	state   State
	err     error
	reader  *Reader
	authURL string // the address to open to sign in, shown when the browser did not open
	wasUp   bool   // signed in once: a later sign-in waits for the owner's click instead of opening a window
	pending *pendingAuth
	clicked bool // the owner pressed "sign in": the next sign-in may open the browser
	fetches int  // sign-in pages opened by this connection attempt
	cancel  context.CancelFunc
	closed  bool
}

type pendingAuth struct {
	state string
	ch    chan authReply
}

type authReply struct{ code, state, iss string }

// NewLocalHub connects to a child `exe stdio -data data`.
func NewLocalHub(exe, data, version string) *Hub {
	return &Hub{version: version, state: Connecting,
		dial: func(ctx context.Context, h *Hub) (Caller, error) { return ConnectLocal(ctx, exe, data, version) }}
}

// NewServerHub connects to a server's /mcp with the normal sign-in, or with a bearer token the owner named (bearer
// non-empty: no sign-in). open shows an address in the system browser.
func NewServerHub(serverURL, bearer, version string, open func(string) error) (*Hub, error) {
	endpoint, err := ServerURL(serverURL)
	if err != nil {
		return nil, err
	}
	h := &Hub{version: version, state: Connecting, open: open, remote: true, code: launchCode()}
	h.dial = func(ctx context.Context, h *Hub) (Caller, error) { return h.dialServer(ctx, endpoint, bearer) }
	h.endpointHost, h.endpointScheme = mustHost(endpoint)
	return h, nil
}

// Host is the server this hub talks to, for the words that name it; empty for a local core.
func (h *Hub) Host() string { return h.endpointHost }

// Code is the short code of this start, shown on the page and in the terminal.
func (h *Hub) Code() string { return h.code }

// launchCode is four characters of an alphabet without look-alikes.
func launchCode() string {
	const alphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	b := make([]byte, 4)
	r := make([]byte, 4)
	if _, err := rand.Read(r); err != nil {
		panic("no randomness: " + err.Error())
	}
	for i := range b {
		b[i] = alphabet[int(r[i])%len(alphabet)]
	}
	return string(b)
}

func mustHost(endpoint string) (host, scheme string) {
	u, _ := url.Parse(endpoint)
	return u.Host, u.Scheme
}

// SetRedirect tells the hub where the sign-in comes back to; the page's server calls it once it listens.
func (h *Hub) SetRedirect(u string) {
	h.mu.Lock()
	h.redirect = u
	h.mu.Unlock()
}

// Snapshot is what a screen needs to know about the connection.
type Snapshot struct {
	State   State
	Err     error
	AuthURL string
	Reader  *Reader
	Remote  bool
}

// Snapshot reads the state.
func (h *Hub) Snapshot() Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return Snapshot{State: h.state, Err: h.err, AuthURL: h.authURL, Reader: h.reader, Remote: h.remote}
}

// Start connects in the background; the page answers with the state meanwhile.
func (h *Hub) Start(ctx context.Context) bool {
	h.mu.Lock()
	if h.cancel != nil || h.closed {
		h.mu.Unlock()
		return false
	}
	ctx, h.cancel = context.WithCancel(ctx)
	h.state, h.err, h.fetches = Connecting, nil, 0
	h.mu.Unlock()
	go h.run(ctx)
	return true
}

func (h *Hub) run(ctx context.Context) {
	c, err := h.dial(ctx, h)
	if err == nil {
		var r *Reader
		if r, err = NewReader(ctx, c); err != nil {
			c.Close()
		} else {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.closed {
				c.Close()
				return
			}
			h.reader, h.state, h.err, h.authURL, h.wasUp = r, Ready, nil, "", true
			h.cancel = nil
			if h.OnReady != nil {
				go h.OnReady()
			}
			return
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cancel = nil
	switch {
	case ctx.Err() != nil:
		return
	case errors.Is(err, ErrSignIn):
		h.state, h.err = NeedsSignIn, err
	default:
		h.state, h.err = Failed, err
	}
}

// SignIn is the owner's click on "sign in": it starts the connection again after a failure or an ended sign-in, and
// lets that sign-in open the browser.
func (h *Hub) SignIn(ctx context.Context) {
	h.mu.Lock()
	st := h.state
	h.mu.Unlock()
	if st != NeedsSignIn && st != Failed {
		return
	}
	// the old session is closed first: closing it talks to the server, and must not use up the click
	h.dropReader()
	h.mu.Lock()
	h.clicked = true
	h.mu.Unlock()
	if !h.Start(ctx) {
		// a connection attempt is still running: the click was not used and must not open a window later by itself
		h.mu.Lock()
		h.clicked = false
		h.mu.Unlock()
	}
}

// Expired is called when a call came back unauthorized: the reader is dropped and a click starts a new sign-in.
func (h *Hub) Expired(err error) {
	h.mu.Lock()
	if h.state == Ready {
		h.state, h.err = NeedsSignIn, err
	}
	h.mu.Unlock()
}

func (h *Hub) dropReader() {
	h.mu.Lock()
	r := h.reader
	h.reader = nil
	h.mu.Unlock()
	if r != nil {
		r.Close()
	}
}

// Close ends the connection; a child core is stopped.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	cancel := h.cancel
	r := h.reader
	h.reader = nil
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if r != nil {
		r.Close()
	}
}

// Callback delivers what the system browser brought back to the sign-in that is waiting for it. It answers false
// for anything else: no sign-in pending, another state, a second delivery. The state is compared in constant time.
func (h *Hub) Callback(state, code, iss string) bool {
	h.mu.Lock()
	p := h.pending
	if p == nil || state == "" || subtle.ConstantTimeCompare([]byte(p.state), []byte(state)) != 1 {
		h.mu.Unlock()
		return false
	}
	h.pending = nil
	h.mu.Unlock()
	select {
	case p.ch <- authReply{code, state, iss}:
	default:
	}
	return true
}

func (h *Hub) dialServer(ctx context.Context, endpoint, bearer string) (Caller, error) {
	hc := &http.Client{CheckRedirect: sameHostOnly, Transport: lockedTo{host: h.endpointHost, scheme: h.endpointScheme, token: bearer}}
	tr := &sdk.StreamableClientTransport{Endpoint: endpoint, HTTPClient: hc, DisableStandaloneSSE: true, MaxRetries: -1}
	if bearer == "" {
		h.mu.Lock()
		redirect := h.redirect
		h.mu.Unlock()
		if redirect == "" {
			return nil, errors.New("no loopback address to sign in to")
		}
		handler, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
			DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
				ClientName: clientName + " " + h.code, RedirectURIs: []string{redirect},
				GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"},
				TokenEndpointAuthMethod: "none",
			}},
			RedirectURL:              redirect,
			AuthorizationCodeFetcher: h.fetchCode,
			// the core's callback carries the issuer (RFC 9207) without its metadata saying so: a matching one is
			// accepted, a different one is still refused
			AcceptUnadvertisedIss: true,
			Client:                &http.Client{CheckRedirect: sameHostOnly, Timeout: 30 * time.Second, Transport: lockedTo{host: h.endpointHost, scheme: h.endpointScheme}},
		})
		if err != nil {
			return nil, err
		}
		tr.OAuthHandler = handler
	}
	cs, err := newClient(h.version).Connect(ctx, tr, nil)
	if err != nil {
		return nil, fmt.Errorf("reach the server: %w", wrapErr(err))
	}
	return &session{cs}, nil
}

// lockedTo is the only way out of the page's server: it talks to one host, adds the bearer token when it has one, and
// reads at most maxAnswer bytes of any answer. The sign-in's own steps (metadata, registration, token) use it too, so
// a server's metadata cannot send the page, or its token, anywhere else.
type lockedTo struct {
	host, scheme, token string
}

const maxAnswer = 16 << 20

// outbound is the one transport: the system's, with a wait for the server's answer, so a server that takes the
// request and says nothing shows as a failed connection and not as a page that waits for ever.
var outbound = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 30 * time.Second
	return t
}()

func (l lockedTo) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != l.host || r.URL.Scheme != l.scheme {
		return nil, fmt.Errorf("the page only talks to %s://%s: refused %s://%s", l.scheme, l.host, r.URL.Scheme, r.URL.Host)
	}
	r = r.Clone(r.Context())
	if l.token != "" {
		r.Header.Set("Authorization", "Bearer "+l.token)
	}
	resp, err := outbound.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	resp.Body = limited{io.LimitReader(resp.Body, maxAnswer), resp.Body}
	return resp, nil
}

type limited struct {
	io.Reader
	io.Closer
}

// fetchCode is the sign-in step the SDK asks for: show the server's page in the system browser and wait for the
// callback. After a first sign-in, a new one (the refresh token ended) waits for the owner's click first, so no window
// opens by itself in the middle of reading.
func (h *Hub) fetchCode(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
	u, err := url.Parse(args.URL)
	if err != nil || u.Host != h.endpointHost || u.Scheme != h.endpointScheme {
		return nil, errors.New("the server's sign-in address is not on the server's own host over https: not opened")
	}
	state := u.Query().Get("state")
	if state == "" {
		return nil, errors.New("the server's sign-in address carries no state")
	}
	p := &pendingAuth{state: state, ch: make(chan authReply, 1)}
	h.mu.Lock()
	// after a first sign-in, one that ended is the owner's to restart: no window opens by itself in the middle of
	// reading, and the call that found it ended fails at once with a state the page can show
	if h.wasUp && !h.clicked {
		h.state, h.err = NeedsSignIn, ErrSignIn
		h.mu.Unlock()
		return nil, fmt.Errorf("%w: the sign-in ended", ErrSignIn)
	}
	h.clicked = false
	if h.fetches++; h.fetches > 2 {
		h.mu.Unlock()
		return nil, errors.New("the server did not accept the sign-in twice: check its address and try again")
	}
	h.pending, h.authURL, h.state = p, args.URL, SigningIn
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.pending == p {
			h.pending = nil
		}
		h.mu.Unlock()
	}()
	if h.open != nil {
		// when it cannot open, the page shows the address and the terminal prints it
		_ = h.open(args.URL)
	}
	select {
	case r := <-p.ch:
		return &auth.AuthorizationResult{Code: r.code, State: r.state, Iss: r.iss}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(signInWait):
		return nil, fmt.Errorf("%w: no one signed in", ErrSignIn)
	}
}

// openCommand is the command that shows an address in the system browser of this platform.
func openCommand(goos, addr string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{addr}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", addr}
	}
	return "xdg-open", []string{addr}
}
