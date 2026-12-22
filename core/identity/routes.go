package identity

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Wrap serves the identity's routes in front of next: discovery (/.well-known), dynamic client registration and the
// token endpoint for MCP clients, the authorization page, the sign-in and the first passkey's setup. Everything else
// goes to next, with the headers every answer carries.
func (i *Identity) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		if i.https {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if !i.serve(w, r) {
			next.ServeHTTP(w, r)
		}
	})
}

func (i *Identity) serve(w http.ResponseWriter, r *http.Request) bool {
	p, m := r.URL.Path, r.Method
	// the MCP clients' own endpoints answer any origin: they carry a bearer token or nothing, never the cookie
	clientFacing := strings.HasPrefix(p, "/.well-known/") || p == "/oauth/token" || p == "/oauth/register"
	if clientFacing {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		if m == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "authorization, content-type, mcp-protocol-version")
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	if m == http.MethodPost {
		if wait := i.wait(p, IPSource{i.opt.ClientIPHeader, i.opt.TrustedProxies}.ClientIP(r)); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(wait))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "too many requests"})
			return true
		}
		// what acts with the session cookie comes from this origin's own pages; the OAuth client endpoints are called by
		// the clients themselves, with no cookie
		if (strings.HasPrefix(p, "/api/") || p == "/oauth/authorize") && !fromOwnPages(r.Header, i.url) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-origin request refused"})
			return true
		}
	}
	lang := i.pageLang(r)
	get := m == http.MethodGet || m == http.MethodHead
	switch {
	case get && (p == "/.well-known/oauth-protected-resource" || p == "/.well-known/oauth-protected-resource/mcp"):
		writeJSON(w, http.StatusOK, i.Auth.ResourceMeta())
	case get && (p == "/.well-known/oauth-authorization-server" || p == "/.well-known/openid-configuration"):
		writeJSON(w, http.StatusOK, i.Auth.ServerMeta())
	case m == http.MethodPost && p == "/oauth/register":
		var body map[string]any
		if !readJSON(w, r, &body) {
			return true
		}
		reply, err := i.Auth.Register(r.Context(), body)
		i.reply(w, reply, err)
	case m == http.MethodPost && p == "/oauth/token":
		form, ok := readForm(w, r)
		if !ok {
			return true
		}
		reply, err := i.Auth.Token(r.Context(), form)
		i.reply(w, reply, err)
	case p == "/oauth/authorize" && (m == http.MethodGet || m == http.MethodPost):
		i.authorize(w, r, lang)
	case get && p == "/sign-in":
		n, err := i.Passkeys.Count(r.Context())
		if err != nil {
			i.fail(w, err)
			return true
		}
		writeHTML(w, http.StatusOK, signInPage(lang, safeNext(r.URL.Query().Get("next")), n > 0))
	case get && p == "/setup":
		n, err := i.Passkeys.Count(r.Context())
		if err != nil {
			i.fail(w, err)
			return true
		}
		if n == 0 {
			writeHTML(w, http.StatusOK, setupPage(lang))
		} else {
			writeHTML(w, http.StatusOK, setupAddPage(lang, i.Auth.Session(r.Context(), r)))
		}
	case get && p == "/access":
		i.accessPage(w, r, lang)
	case m == http.MethodPost && (p == "/api/access/revoke" || p == "/api/access/lower"):
		i.accessAct(w, r, p == "/api/access/revoke")
	case get && p == "/assets/auth.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = io.WriteString(w, authJS)
	case m == http.MethodPost && p == "/api/auth/passkey/options":
		o, err := i.Passkeys.RequestOptions(r.Context())
		i.send(w, o, err)
	case m == http.MethodPost && p == "/api/auth/passkey":
		var body struct {
			Assertion Assertion `json:"assertion"`
		}
		if !readJSON(w, r, &body) {
			return true
		}
		if err := i.Passkeys.Verify(r.Context(), body.Assertion); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
			return true
		}
		i.signedIn(w, r)
	case m == http.MethodPost && p == "/api/auth/step-up/options":
		i.stepUpOptions(w, r)
	case m == http.MethodPost && p == "/api/auth/passkey/add":
		i.passkeyAdd(w, r)
	case m == http.MethodPost && p == "/api/auth/sign-out":
		i.Auth.EndSession(r.Context(), r)
		http.SetCookie(w, Cookie("", i.https))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case m == http.MethodPost && p == "/api/auth/approval/passkey":
		var body struct {
			Waiter       string       `json:"waiter"`
			Label        string       `json:"label"`
			Registration Registration `json:"registration"`
		}
		if !readJSON(w, r, &body) {
			return true
		}
		if err := i.passkeyAccept(r.Context(), body.Waiter, body.Registration, body.Label); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return true
		}
		// no session: the owner signs in with the passkey just made
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case m == http.MethodPost && p == "/api/auth/pair":
		i.pair(w, r, lang)
	// a page an older version served, still open: it asks for a code it will not get
	case m == http.MethodPost && p == "/api/auth/approval/start":
		writeJSON(w, http.StatusConflict, map[string]any{"error": rawText(lang, "oldPage", nil)})
	case m == http.MethodPost && p == "/api/auth/approval/poll":
		writeJSON(w, http.StatusOK, map[string]any{"state": "expired"})
	case m == http.MethodPost && p == "/api/auth/approval/cancel":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		return false
	}
	return true
}

// pair takes the code `kedalio-core pair` printed, typed in the page it belongs to: the consent page of the app being
// connected, or (purpose passkey) the setup page. The code comes only in the body, and only to this browser does the
// answer go.
func (i *Identity) pair(w http.ResponseWriter, r *http.Request, lang string) {
	var body struct {
		Code    string            `json:"code"`
		Purpose string            `json:"purpose"`
		Scope   string            `json:"scope"`
		Params  map[string]string `json:"params"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ip := IPSource{i.opt.ClientIPHeader, i.opt.TrustedProxies}.ClientIP(r)
	switch body.Purpose {
	case "":
		params := url.Values{}
		for k, v := range body.Params {
			params.Set(k, v)
		}
		// whatever a link put in the page's address, the pair code is no part of the request and goes nowhere with it
		params.Del("code")
		got, err := i.Auth.ConnectPair(r.Context(), body.Code, params, body.Scope, ip, r.Header.Get("User-Agent"))
		if err != nil {
			i.pairFailed(w, lang, err)
			return
		}
		reply := map[string]any{"redirect": got.Redirect}
		if got.Narrowed {
			reply["notice"] = rawText(lang, "given_"+got.Scope, nil)
		}
		writeJSON(w, http.StatusOK, reply)
	case "passkey":
		waiter, err := i.Auth.PairPasskey(r.Context(), body.Code, ip, r.Header.Get("User-Agent"))
		if err != nil {
			i.pairFailed(w, lang, err)
			return
		}
		o, err := i.Passkeys.CreationOptions(r.Context(), i.opt.Name)
		if err != nil {
			i.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"waiter": waiter, "options": o})
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unknown purpose"})
	}
}

// pairErrors is what the page says for each reason a code was not taken.
var pairErrors = []struct {
	err error
	key string
}{
	{ErrPairUnknown, "pairUnknown"}, {ErrPairExpired, "pairExpired"}, {ErrPairUsed, "pairUsed"},
	{ErrPairReplaced, "pairReplaced"}, {ErrPairVoided, "pairVoided"}, {ErrPairForPasskey, "pairForPasskey"},
	{ErrPairForClient, "pairForClient"}, {ErrPasskeyOnly, "passkeyOnly"},
}

func (i *Identity) pairFailed(w http.ResponseWriter, lang string, err error) {
	var invalid *InvalidRequestError
	if errors.As(err, &invalid) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": invalid.Message})
		return
	}
	for _, e := range pairErrors {
		if errors.Is(err, e.err) {
			status := http.StatusBadRequest
			if e.err == ErrPasskeyOnly {
				status = http.StatusForbidden
			}
			command := i.pairCommand()
			if e.err == ErrPairForClient {
				command += " -passkey"
			}
			writeJSON(w, status, map[string]any{"error": rawText(lang, e.key, map[string]string{"command": command})})
			return
		}
	}
	i.fail(w, err)
}

// pairCommand is the line that prints a code, as this installation is run.
func (i *Identity) pairCommand() string {
	if i.opt.Container {
		return "docker compose exec core kedalio-core pair"
	}
	return "kedalio-core pair"
}

// wait is how many seconds a POST must wait before it may go (0: now), by the path's bucket.
func (i *Identity) wait(path, ip string) int {
	now := time.Now()
	// /api/auth/pair has none: the code's entropy is what stands against guessing, and behind a proxy that names no
	// address everyone shares a bucket, so a right code would be refused
	switch path {
	case "/api/auth/passkey", "/api/auth/passkey/options", "/api/auth/approval/passkey", "/api/auth/step-up/options",
		"/api/auth/passkey/add":
		return i.forms.Take(ip, now)
	case "/api/access/revoke", "/api/access/lower":
		// its own bucket: POSTs here must not delay the owner's passkey sign-in
		return i.access.Take(ip, now)
	case "/oauth/token":
		return i.token.Take(ip, now)
	case "/oauth/register":
		// the address first: one that is already refused must not spend the global bucket, or it drains it for the rest
		if w := i.register.Take(ip, now); w > 0 {
			return w
		}
		return i.registerAll.Take("*", now)
	}
	return 0
}

func (i *Identity) authorize(w http.ResponseWriter, r *http.Request, lang string) {
	var params url.Values
	if r.Method == http.MethodPost {
		var ok bool
		if params, ok = readForm(w, r); !ok {
			return
		}
	} else {
		params = r.URL.Query()
	}
	decision := params.Get("decision")
	params.Del("decision")
	// the step-up rides with the consent and is never an OAuth parameter
	nonce, proof := params.Get("step_up_nonce"), params.Get("step_up_assertion")
	params.Del("step_up_nonce")
	params.Del("step_up_assertion")
	client, message, err := i.Auth.CheckAuthorize(r.Context(), params)
	if err != nil {
		i.fail(w, err)
		return
	}
	if client == nil {
		writeHTML(w, http.StatusBadRequest, errorPage(lang, message))
		return
	}
	if !i.Auth.Session(r.Context(), r) {
		params.Del("code") // a pair code has no business in an address: it is not carried on
		// opening the page makes nothing: the code comes from the server's terminal
		n, err := i.Passkeys.Count(r.Context())
		if err != nil {
			i.fail(w, err)
			return
		}
		if n > 0 {
			writeHTML(w, http.StatusOK, passkeyOnlyPage(lang, client.Name, "/oauth/authorize?"+params.Encode()))
			return
		}
		writeHTML(w, http.StatusOK, approvalPage(lang, client.Name, params))
		return
	}
	if r.Method == http.MethodGet {
		writeHTML(w, http.StatusOK, consentPage(lang, client.Name, params))
		return
	}
	var to string
	if decision == "allow" {
		// the session alone does not connect a client: the owner's passkey signs this very consent
		var a Assertion
		if json.Unmarshal([]byte(proof), &a) != nil {
			a = Assertion{}
		}
		act := consentAct(params, i.Auth.SessionID(r.Context(), r))
		act.Nonce = nonce
		err = i.Passkeys.ApplyStepUp(r.Context(), act, a, func(tx *sql.Tx) (err error) {
			to, err = i.Auth.issueCode(r.Context(), tx, params)
			return err
		})
		if errors.Is(err, ErrStepUp) {
			writeHTML(w, http.StatusForbidden, errorPage(lang, t(lang, "stepUpNeeded", nil)))
			return
		}
	} else {
		to, err = i.Auth.Denied(params)
	}
	if err != nil {
		i.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusFound)
}

// consentAct is the act of agreeing to p, a request CheckAuthorize accepted: the passkey signs all of it.
func consentAct(p url.Values, session string) StepUp {
	return StepUp{Action: ActionConsent, Client: p.Get("client_id"), Scope: Scope, Session: session, Redirect: p.Get("redirect_uri"),
		Challenge: p.Get("code_challenge"), Resource: p.Get("resource"), State: p.Get("state")}
}

// stepUpOptions is the challenge a step-up is asked with. It needs the session; the act is named by the server's own
// constants and the nonce is the server's, so the client only says which client it means to connect.
func (i *Identity) stepUpOptions(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action        string `json:"action"`
		ClientID      string `json:"client_id"`
		RedirectURI   string `json:"redirect_uri"`
		CodeChallenge string `json:"code_challenge"`
		Resource      string `json:"resource"`
		State         string `json:"state"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	sid := i.Auth.SessionID(r.Context(), r)
	if sid == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "sign in first"})
		return
	}
	if body.Action == ActionAddPasskey {
		o, nonce, err := i.Passkeys.StepUpOptions(r.Context(), StepUp{Action: ActionAddPasskey, Session: sid})
		if err != nil {
			i.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"options": o, "nonce": nonce})
		return
	}
	if body.Action != ActionConsent || body.ClientID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unknown action"})
		return
	}
	// the same checks as the consent itself, so what the passkey signs is what the server would accept
	p := url.Values{"client_id": {body.ClientID}, "redirect_uri": {body.RedirectURI}, "response_type": {"code"},
		"code_challenge": {body.CodeChallenge}, "code_challenge_method": {"S256"}, "resource": {body.Resource}, "state": {body.State}}
	c, message, err := i.Auth.CheckAuthorize(r.Context(), p)
	if err != nil {
		i.fail(w, err)
		return
	}
	if c == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": message})
		return
	}
	o, nonce, err := i.Passkeys.StepUpOptions(r.Context(), consentAct(p, sid))
	if err != nil {
		i.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": o, "nonce": nonce})
}

// passkeyAdd starts another passkey for a signed-in owner who confirms with one they have: the answer is what the
// setup page makes it with, as the poll of an approved code gives for the first.
func (i *Identity) passkeyAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Nonce     string    `json:"nonce"`
		Assertion Assertion `json:"assertion"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	sid := i.Auth.SessionID(r.Context(), r)
	if sid == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "sign in first"})
		return
	}
	waiter, err := i.addStart(r.Context(), sid, body.Nonce, body.Assertion)
	if errors.Is(err, ErrStepUp) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": err.Error()})
		return
	}
	if err != nil {
		i.fail(w, err)
		return
	}
	o, err := i.Passkeys.CreationOptions(r.Context(), i.opt.Name)
	if err != nil {
		i.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"waiter": waiter, "options": o})
}

// accessPage lists the approved clients for a signed-in owner; anyone else goes to sign in and comes back.
func (i *Identity) accessPage(w http.ResponseWriter, r *http.Request, lang string) {
	if !i.Auth.Session(r.Context(), r) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Location", "/sign-in?next="+url.QueryEscape("/access"))
		w.WriteHeader(http.StatusSeeOther)
		return
	}
	list, err := i.Auth.ApprovedClients(r.Context())
	if err != nil {
		i.fail(w, err)
		return
	}
	writeHTML(w, http.StatusOK, accessPage(lang, list))
}

// accessAct is revoking a client or lowering its scope, the two acts the access page makes with the session alone: they
// only narrow access. The client must exist; lowering goes through LowerClientScope, which refuses anything but a narrower scope.
func (i *Identity) accessAct(w http.ResponseWriter, r *http.Request, revoke bool) {
	var body struct {
		ClientID string `json:"client_id"`
		Scope    string `json:"scope"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if !i.Auth.Session(r.Context(), r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "sign in first"})
		return
	}
	var found bool
	var err error
	if revoke {
		found, err = i.Auth.RevokeClient(r.Context(), body.ClientID)
	} else {
		found, err = i.Auth.LowerClientScope(r.Context(), body.ClientID, body.Scope)
	}
	switch {
	case errors.Is(err, ErrNotLower):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
	case err != nil:
		i.fail(w, err)
	case !found:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown client"})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

// signedIn gives the browser a session.
func (i *Identity) signedIn(w http.ResponseWriter, r *http.Request) {
	token, err := i.Auth.NewSession(r.Context(), r.Header.Get("User-Agent"))
	if err != nil {
		i.fail(w, err)
		return
	}
	http.SetCookie(w, Cookie(token, i.https))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (i *Identity) reply(w http.ResponseWriter, r Reply, err error) {
	if err != nil {
		i.fail(w, err)
		return
	}
	writeJSON(w, r.Status, r.JSON)
}

func (i *Identity) send(w http.ResponseWriter, v map[string]any, err error) {
	if err != nil {
		i.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// fail answers a failure of the core itself; what went wrong is for the log, not for the client.
func (i *Identity) fail(w http.ResponseWriter, err error) {
	slog.Error("identity: request failed", "err", err)
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal error"})
}

// safeNext is a `next` the sign-in may send the browser to: a path on this origin, never elsewhere; empty otherwise.
// A browser drops tabs and newlines from a URL and reads a backslash as a slash, so "/\t/evil.com" and "/\evil.com"
// both become "//evil.com": no control character and no backslash passes, raw or percent-encoded, and nothing that
// decodes to a double slash.
func safeNext(next string) string {
	dec, err := url.PathUnescape(next)
	if err != nil {
		return ""
	}
	for _, s := range []string{next, dec} {
		if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsRune(s, '\\') {
			return ""
		}
		for _, c := range s {
			if c < 0x20 || c == 0x7f {
				return ""
			}
		}
	}
	return next
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeHTML(w http.ResponseWriter, status int, body string) {
	pageHeaders(w.Header())
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// readBody reads a body capped at bodyLimit; it answers 413 itself when the body is over.
func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bodyLimit))
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "request body too large"})
		return nil, false
	}
	return b, true
}

// readJSON decodes a JSON object body into v; a body that is not one is an empty object, as the clients that send
// nothing expect (the handlers refuse what is missing).
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	b, ok := readBody(w, r)
	if ok {
		_ = json.Unmarshal(b, v)
	}
	return ok
}

func readForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	b, ok := readBody(w, r)
	if !ok {
		return nil, false
	}
	f, _ := url.ParseQuery(string(b))
	if f == nil {
		f = url.Values{}
	}
	return f, true
}
