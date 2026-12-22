package identity

import (
	_ "embed"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// The few pages the core shows itself: signing in with a passkey, making the first passkey, and agreeing to connect an
// MCP client. No inline script (the CSP allows only /assets/auth.js); the strings are in the catalogue below, Italian
// carrying every English key (a test holds that).

//go:embed auth.js
var authJS string

// texts is the catalogue: language, then key.
var texts = map[string]map[string]string{
	"en": {
		"title":          "Kedalio",
		"tagline":        "Your memory, your tasks and your projects, for your agents.",
		"signIn":         "Sign in",
		"signInIntro":    "Sign in to your Kedalio.",
		"passkey":        "Sign in with a passkey",
		"passkeyWhat":    "A passkey is your fingerprint, your face or your device's PIN, in place of a password.",
		"noPasskey":      "There is no passkey yet. You can make one at /setup (it asks for an approval code on the server).",
		"signedIn":       "You are signed in. You can close this page.",
		"setupTitle":     "Make a passkey",
		"setupIntro":     "A passkey lets you sign in without a code. It is optional. Once you have one, a new client connects only with it: approval codes stop working.",
		"setupCreate":    "Get a code",
		"setupDone":      "Passkey saved. Next time a client connects, choose \"Sign in with a passkey\".",
		"setupAddIntro":  "This Kedalio has a passkey. To add another, confirm with one you have.",
		"setupAdd":       "Add a passkey",
		"connectTitle":   "Connect {client}",
		"connectIntro":   "{client} asks to use your Kedalio: memory, tasks and your agents.",
		"connectTo":      "After you allow, the sign-in goes to {to}. The name {client} is what the app calls itself: it is not verified.",
		"consentCheck":   "It says it is {client}; Kedalio cannot check this. If you connect, this browser goes to {to}. Connect only if you started this yourself, just now.",
		"approveLead":    "To connect, approve this code. It is good for 10 minutes.",
		"approveWait":    "Getting a code...",
		"approveCli":     "On the server, run: docker compose exec core kedalio-core approve {code}",
		"approveAsk":     "Or ask a Claude already connected to this Kedalio, on this computer: approve {code}",
		"approveCheck":   "Approve only if you started this connection yourself, just now. Someone who asks you to approve a code may be trying to get into your Kedalio.",
		"approveLeft":    "Expires in {time}",
		"approveExpired": "The code expired.",
		"approveAgain":   "Get a new code",
		"passkeyOnly":    "This Kedalio has a passkey, so a new client connects only with it, in this browser.",
		"passkeyLost":    "Lost your passkey? On the server, kedalio-core passkeys list and passkeys remove bring the codes back.",
		"approveDenied":  "The request was refused.",
		"oldPage":        "This page is from before an update. Reload it.",
		"pairUnknown":    "That code is not right. Codes never contain 0, O, 1, I or L.",
		"pairExpired":    "That code expired. Run the command again for a new one.",
		"pairUsed":       "That code was already used. Run the command again for a new one.",
		"pairReplaced":   "That code was replaced by a newer one. Type the newest.",
		"pairVoided":     "That code no longer works: a passkey was made after it. Run the command again for a new one.",
		"pairForPasskey": "That code is for making a passkey, at /setup. To connect an app, run: {command}",
		"pairForClient":  "That code is for connecting an app. To make a passkey, run: {command}",
		"given_read":     "Access given: only read.",
		"given_inbox":    "Access given: read and leave notes.",
		"setupLead":      "To make the passkey, approve this code on the server. It is good for 10 minutes.",
		"allow":          "Connect",
		"stepUpNeeded":   "Connecting a client needs your passkey, and it was not given. Go back and try again.",
		"stepUpHint":     "Your passkey will ask you to confirm.",
		"deny":           "Cancel",
		"invalid":        "This link is not valid.",
		"failed":         "That did not work: {why}",
		"accessTitle":    "Access",
		"accessIntro":    "The clients you approved. Revoking or lowering takes effect on their next call. Nothing here raises access.",
		"accessNone":     "No client is connected.",
		"accessLocal":    "local",
		"accessCloud":    "cloud",
		"accessScope":    "Scope",
		"accessApproved": "Approved",
		"accessUsed":     "Last used",
		"accessNever":    "never",
		"accessLower":    "Lower to {scope}",
		"accessRevoke":   "Revoke",
		"accessSure":     "Revoke this client? It will have to be approved again.",
		"accessRaise":    "To raise a scope, run on the server: kedalio-core clients scope <id> <level>",
		"accessOpen":     "Manage access",
	},
	"it": {
		"title":          "Kedalio",
		"tagline":        "La tua memoria, i tuoi compiti e i tuoi progetti, per i tuoi agenti.",
		"signIn":         "Accedi",
		"signInIntro":    "Accedi al tuo Kedalio.",
		"passkey":        "Accedi con una passkey",
		"passkeyWhat":    "Una passkey è la tua impronta, il tuo volto o il PIN del dispositivo, al posto di una password.",
		"noPasskey":      "Non c'è ancora nessuna passkey. Puoi crearla su /setup (chiede un codice di approvazione sul server).",
		"signedIn":       "Hai effettuato l'accesso. Puoi chiudere questa pagina.",
		"setupTitle":     "Crea una passkey",
		"setupIntro":     "Una passkey ti permette di accedere senza codice. È facoltativa. Quando ne hai una, un nuovo client si collega solo con quella: i codici di approvazione non valgono più.",
		"setupCreate":    "Ottieni un codice",
		"setupDone":      "Passkey salvata. La prossima volta che un client si collega, scegli \"Accedi con una passkey\".",
		"setupAddIntro":  "Questo Kedalio ha una passkey. Per aggiungerne un’altra, conferma con una che hai.",
		"setupAdd":       "Aggiungi una passkey",
		"connectTitle":   "Collega {client}",
		"connectIntro":   "{client} chiede di usare il tuo Kedalio: memoria, task e i tuoi agenti.",
		"connectTo":      "Dopo il consenso l'accesso va a {to}. Il nome {client} è quello che l'app dichiara di sé: non verificato.",
		"consentCheck":   "Dice di essere {client}; Kedalio non può verificarlo. Se colleghi, questo browser va a {to}. Collega solo se l’hai avviato tu, proprio ora.",
		"approveLead":    "Per collegarti, approva questo codice. Vale 10 minuti.",
		"approveWait":    "Preparo il codice...",
		"approveCli":     "Sul server esegui: docker compose exec core kedalio-core approve {code}",
		"approveAsk":     "Oppure chiedi a un Claude già collegato a questo Kedalio, su questo computer: approva {code}",
		"approveCheck":   "Approva solo se hai avviato tu questo collegamento, proprio ora. Chi ti chiede di approvare un codice potrebbe voler entrare nel tuo Kedalio.",
		"approveLeft":    "Scade tra {time}",
		"approveExpired": "Il codice è scaduto.",
		"approveAgain":   "Nuovo codice",
		"passkeyOnly":    "Questo Kedalio ha una passkey, quindi un nuovo client si collega solo con quella, in questo browser.",
		"passkeyLost":    "Hai perso la passkey? Sul server, kedalio-core passkeys list e passkeys remove riattivano i codici.",
		"approveDenied":  "La richiesta è stata rifiutata.",
		"oldPage":        "Questa pagina è di prima di un aggiornamento. Ricaricala.",
		"pairUnknown":    "Il codice non è giusto. I codici non contengono mai 0, O, 1, I o L.",
		"pairExpired":    "Il codice è scaduto. Esegui di nuovo il comando per averne uno nuovo.",
		"pairUsed":       "Il codice è già stato usato. Esegui di nuovo il comando per averne uno nuovo.",
		"pairReplaced":   "Il codice è stato sostituito da uno più recente. Scrivi l'ultimo.",
		"pairVoided":     "Il codice non vale più: dopo è stata creata una passkey. Esegui di nuovo il comando per averne uno nuovo.",
		"pairForPasskey": "Questo codice serve a creare una passkey, su /setup. Per collegare un'app esegui: {command}",
		"pairForClient":  "Questo codice serve a collegare un'app. Per creare una passkey esegui: {command}",
		"given_read":     "Accesso concesso: solo lettura.",
		"given_inbox":    "Accesso concesso: leggere e lasciare note.",
		"setupLead":      "Per creare la passkey, approva questo codice sul server. Vale 10 minuti.",
		"allow":          "Collega",
		"stepUpNeeded":   "Per collegare un client serve la tua passkey, e non è stata data. Torna indietro e riprova.",
		"stepUpHint":     "La passkey ti chiederà di confermare.",
		"deny":           "Annulla",
		"invalid":        "Questo link non è valido.",
		"failed":         "Non è andata: {why}",
		"accessTitle":    "Accessi",
		"accessIntro":    "I client che hai approvato. Revocare o abbassare vale dalla loro prossima chiamata. Qui non si alza nessun accesso.",
		"accessNone":     "Nessun client collegato.",
		"accessLocal":    "locale",
		"accessCloud":    "cloud",
		"accessScope":    "Ambito",
		"accessApproved": "Approvato",
		"accessUsed":     "Ultimo uso",
		"accessNever":    "mai",
		"accessLower":    "Abbassa a {scope}",
		"accessRevoke":   "Revoca",
		"accessSure":     "Revocare questo client? Dovrà essere approvato di nuovo.",
		"accessRaise":    "Per alzare un ambito, sul server esegui: kedalio-core clients scope <id> <livello>",
		"accessOpen":     "Gestisci gli accessi",
	},
}

// langOf is the page's language from the browser's Accept-Language: Italian when it comes first, English otherwise.
func langOf(accept string) string {
	first, _, _ := strings.Cut(accept, ",")
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(first)), "it") {
		return "it"
	}
	return "en"
}

// pageLang is the language of a page: the instance's own setting when it has one, else the browser's.
func (i *Identity) pageLang(r *http.Request) string {
	switch l := strings.ToLower(strings.TrimSpace(i.opt.Language)); {
	case l == "it" || strings.HasPrefix(l, "ital"):
		return "it"
	case l != "":
		return "en"
	}
	return langOf(r.Header.Get("Accept-Language"))
}

var varRe = regexp.MustCompile(`\{(\w+)\}`)

func t(lang, key string, vars map[string]string) string {
	return html.EscapeString(rawText(lang, key, vars))
}

// rawText is a text of the catalogue as it is, for a JSON answer the script shows as text.
func rawText(lang, key string, vars map[string]string) string {
	return varRe.ReplaceAllStringFunc(texts[lang][key], func(m string) string { return vars[m[1:len(m)-1]] })
}

// pageHeaders are the headers every page carries: no inline script, no framing.
func pageHeaders(h http.Header) {
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; connect-src 'self'; "+
		"form-action 'self' https: http://localhost:* http://127.0.0.1:*; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
}

const css = `:root{--bg:#fcfafa;--surface:#fff;--raised:#f3eff0;--line:#e7e1e3;--fg:#140e11;--dim:#665d61;--accent:#a82f5e;
--accent-hi:#8e244d;--accent-wash:#f6e3ea;--on-accent:#fff;--crit:#b5361c;--crit-wash:#fbe4de;
--shadow:0 1px 2px rgba(20,14,17,.05),0 0 0 1px rgba(20,14,17,.07),0 12px 40px rgba(20,14,17,.08);
--sans:"Inter",ui-sans-serif,system-ui,sans-serif;color-scheme:light}
@media(prefers-color-scheme:dark){:root{--bg:#0f0d0e;--surface:#141113;--raised:#181517;--line:#2b2729;--fg:#f3eff0;--dim:#a69ea1;
--accent:#e889aa;--accent-hi:#f2a9c2;--accent-wash:#331622;--on-accent:#140e11;--crit:#f08a70;--crit-wash:#34160f;
--shadow:0 0 0 1px rgba(255,255,255,.07),0 12px 40px rgba(0,0,0,.5);color-scheme:dark}}
*{box-sizing:border-box}
body{margin:0;min-height:100dvh;display:grid;place-items:center;padding:32px 16px;background:var(--bg);color:var(--fg);font:15px/1.5 var(--sans)}
.card{width:100%;max-width:27rem;background:var(--surface);border-radius:6px;box-shadow:var(--shadow);padding:32px}
.brand{margin-bottom:24px;font-weight:700;font-size:18px;letter-spacing:-.01em}
h1{margin:0 0 6px;font-size:24px;line-height:1.2;font-weight:700;letter-spacing:-.02em;text-wrap:balance}
p{margin:0 0 12px;text-wrap:pretty}
.lead,.hint{color:var(--dim)}
.hint{font-size:13px;margin:6px 0 0}
.lead{margin-bottom:20px}
button{display:flex;align-items:center;justify-content:center;width:100%;height:44px;padding:0 16px;border-radius:6px;
border:1px solid var(--line);background:var(--surface);color:var(--fg);font:inherit;font-weight:600;cursor:pointer}
button:hover{background:var(--raised)}
button:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
button.pri{background:var(--accent);color:var(--on-accent);border-color:transparent}button.pri:hover{background:var(--accent-hi)}
a.pri{display:flex;align-items:center;justify-content:center;height:44px;border-radius:6px;background:var(--accent);color:var(--on-accent);
font-weight:600;text-decoration:none}a.pri:hover{background:var(--accent-hi)}a.pri:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
button.ghost{background:none;border-color:transparent;color:var(--accent)}button.ghost:hover{background:var(--accent-wash)}
#error{margin:0 0 16px;padding:10px 12px;border-radius:6px;background:var(--crit-wash);color:var(--crit);font-weight:600;font-size:14px}
#error:empty{display:none}
.stack{display:grid;gap:8px;margin-top:20px}
.note{margin:0 0 20px;padding:10px 12px;border-radius:6px;background:var(--accent-wash);font-size:14px}
.tag{margin:24px 0 0;padding-top:16px;border-top:1px solid var(--line);color:var(--dim);font-size:13px;text-wrap:balance}
.code{margin:16px 0 8px;padding:16px;border-radius:6px;background:var(--raised);text-align:center;font:700 32px/1.2 ui-monospace,monospace;letter-spacing:.12em}
.cmd{margin:0 0 12px;padding:8px 10px;border-radius:6px;background:var(--raised);font:13px ui-monospace,monospace;word-break:break-all}
a{color:var(--accent)}
.hidden{display:none!important}
body[data-view=access] .card{max-width:44rem}
.client{margin:0 0 12px;padding:12px;border:1px solid var(--line);border-radius:6px}
.client h2{margin:0 0 4px;font-size:16px;word-break:break-word}
.client dl{margin:0 0 8px;display:grid;grid-template-columns:max-content 1fr;gap:2px 12px;font-size:13px;color:var(--dim)}
.client dd{margin:0;word-break:break-word}
.row{display:flex;flex-wrap:wrap;gap:8px}.row button{width:auto;height:36px;font-size:13px}
button.crit{color:var(--crit)}
@media(max-width:560px){body{display:block;padding:0}.card{max-width:none;min-height:100dvh;border-radius:0;box-shadow:none;padding:28px 20px 32px}
button{height:46px}}`

func page(lang, view, heading, body string, data map[string]string) string {
	attrs := ` data-view="` + html.EscapeString(view) + `" data-lang="` + lang + `"`
	for k, v := range data {
		attrs += ` data-` + k + `="` + html.EscapeString(v) + `"`
	}
	script := "/assets/auth.js"
	strs, _ := json.Marshal(texts[lang]) // escapes < > & as \u00xx: safe inside a script element
	return `<!doctype html><html lang="` + lang + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark"><title>` + t(lang, "title", nil) + `</title><style>` + css + `</style></head>
<body` + attrs + `><main class="card"><header class="brand">` + t(lang, "title", nil) + `</header>` + heading +
		`<p id="error" role="alert"></p>` + body + `<p class="tag">` + t(lang, "tagline", nil) + `</p></main>
<script type="application/json" id="strings">` + string(strs) + `</script>
<script src="` + script + `"></script></body></html>`
}

// signInPage is the sign-in. `next` is where the browser goes after (a path on this origin, or empty); a core with no
// passkey yet says where to make the first.
func signInPage(lang, next string, hasPasskey bool) string {
	body := `<section id="main"><p class="lead">` + t(lang, "signInIntro", nil) + `</p>`
	if hasPasskey {
		body += `<button id="passkey" class="pri">` + t(lang, "passkey", nil) + `</button><p class="hint">` + t(lang, "passkeyWhat", nil) + `</p>`
	} else {
		body += `<p class="note">` + t(lang, "noPasskey", nil) + `</p>`
	}
	body += `</section><section id="done" class="hidden"><p>` + t(lang, "signedIn", nil) + `</p><p><a href="/access">` + t(lang, "accessOpen", nil) + `</a></p></section>`
	return page(lang, "sign-in", `<h1>`+t(lang, "signIn", nil)+`</h1>`, body, map[string]string{"next": next})
}

// waitBlock is what both approval pages show while the owner approves: the code, the time left, how to approve, and the
// buttons. The script fills it in.
func waitBlock(lang, leadKey string, hidden bool) string {
	class := ""
	if hidden {
		class = ` class="hidden"`
	}
	return `<div id="wait"` + class + `><p>` + t(lang, leadKey, nil) + `</p><p id="code" class="code" aria-live="polite">` + t(lang, "approveWait", nil) + `</p>` +
		`<p id="left" class="hint"></p><div id="how" class="hidden"><p id="cli" class="cmd"></p><p id="ask" class="hint hidden"></p></div>` +
		`<div class="stack"><button id="again" class="pri hidden">` + t(lang, "approveAgain", nil) + `</button><button id="cancel" class="ghost hidden">` +
		t(lang, "deny", nil) + `</button></div></div>`
}

// setupPage makes a passkey. A code is asked for only when the owner presses the button, so opening the page starts nothing.
func setupPage(lang string) string {
	return page(lang, "setup", `<h1>`+t(lang, "setupTitle", nil)+`</h1>`,
		`<section id="main"><p class="lead">`+t(lang, "setupIntro", nil)+`</p><button id="create" class="pri">`+t(lang, "setupCreate", nil)+
			`</button><p class="hint">`+t(lang, "passkeyWhat", nil)+`</p>`+waitBlock(lang, "setupLead", true)+`</section><section id="done" class="hidden"><p>`+
			t(lang, "setupDone", nil)+`</p></section>`, nil)
}

// consentPage is agreeing to connect an MCP client. The OAuth parameters ride along as hidden fields.
func consentPage(lang, client string, params map[string][]string) string {
	var hidden strings.Builder
	for k, vs := range params {
		for _, v := range vs {
			hidden.WriteString(`<input type="hidden" name="` + html.EscapeString(k) + `" value="` + html.EscapeString(v) + `">`)
		}
	}
	vars := map[string]string{"client": client}
	// the name is whatever the client registered with, so the page also shows where the sign-in will be sent
	to := map[string]string{"client": client, "to": redirectTarget(params["redirect_uri"])}
	return page(lang, "consent", `<h1>`+t(lang, "connectTitle", vars)+`</h1>`,
		`<p class="lead">`+t(lang, "connectIntro", vars)+`</p><p class="hint">`+t(lang, "consentCheck", to)+`</p><form id="consent" method="post" action="/oauth/authorize">`+hidden.String()+
			`<div class="stack"><button id="allow" name="decision" value="allow" class="pri">`+t(lang, "allow", nil)+
			`</button><p class="hint">`+t(lang, "stepUpHint", nil)+`</p><button name="decision" value="deny" class="ghost">`+t(lang, "deny", nil)+`</button></div></form>`, nil)
}

// approvalPage is how a client with no session is connected: the page asks for a code and waits for the owner to
// approve it (kedalio-core approve, or a connected client), then goes on to the client. The OAuth parameters ride along
// as hidden fields and the script posts them. It is for an owner with no passkey (passkeyOnlyPage is the other).
func approvalPage(lang, client string, params map[string][]string) string {
	var hidden strings.Builder
	for k, vs := range params {
		for _, v := range vs {
			hidden.WriteString(`<input type="hidden" name="` + html.EscapeString(k) + `" value="` + html.EscapeString(v) + `">`)
		}
	}
	vars := map[string]string{"client": client}
	to := map[string]string{"client": client, "to": redirectTarget(params["redirect_uri"])}
	body := `<p class="lead">` + t(lang, "connectIntro", vars) + `</p><p class="hint">` + t(lang, "connectTo", to) + `</p>` +
		`<form id="params">` + hidden.String() + `</form><p class="note">` + t(lang, "approveCheck", nil) + `</p>` +
		waitBlock(lang, "approveLead", false)
	return page(lang, "pair", `<h1>`+t(lang, "connectTitle", vars)+`</h1>`, `<section id="main">`+body+`</section>`, nil)
}

// passkeyLink signs in with a passkey and comes back to next.
func passkeyLink(lang, next string) string {
	return `<p><a class="pri" href="/sign-in?next=` + html.EscapeString(url.QueryEscape(next)) + `">` + t(lang, "passkey", nil) + `</a></p>`
}

// passkeyLost is the way out for an owner who cannot use the passkey.
func passkeyLost(lang string) string {
	return `<p class="hint">` + t(lang, "passkeyLost", nil) + `</p>`
}

// passkeyOnlyPage is a new client's page when the owner has a passkey and this browser no session: no code, only the
// sign-in.
func passkeyOnlyPage(lang, client, next string) string {
	vars := map[string]string{"client": client}
	return page(lang, "passkey-only", `<h1>`+t(lang, "connectTitle", vars)+`</h1>`,
		`<section id="main"><p class="lead">`+t(lang, "connectIntro", vars)+`</p><p class="note">`+t(lang, "passkeyOnly", nil)+`</p>`+
			passkeyLink(lang, next)+passkeyLost(lang)+`</section>`, nil)
}

// setupAddPage is /setup once there is a passkey: another one is made by confirming with it.
func setupAddPage(lang string, signedIn bool) string {
	body := `<section id="main"><p class="lead">` + t(lang, "setupAddIntro", nil) + `</p>`
	if signedIn {
		body += `<button id="add" class="pri">` + t(lang, "setupAdd", nil) + `</button><p class="hint">` + t(lang, "passkeyWhat", nil) + `</p>`
	} else {
		body += passkeyLink(lang, "/setup")
	}
	view := "setup-signed-out"
	if signedIn {
		view = "setup-add"
	}
	return page(lang, view, `<h1>`+t(lang, "setupTitle", nil)+`</h1>`,
		body+passkeyLost(lang)+`</section><section id="done" class="hidden"><p>`+t(lang, "setupDone", nil)+`</p></section>`, nil)
}

func errorPage(lang, message string) string {
	return page(lang, "error", `<h1>`+t(lang, "invalid", nil)+`</h1>`, `<p class="lead">`+html.EscapeString(message)+`</p>`, nil)
}

// redirectTarget is the scheme and host:port a redirect URI points at, without its path or query, for the consent page.
func redirectTarget(uris []string) string {
	if len(uris) == 0 {
		return "?"
	}
	u, err := url.Parse(uris[0])
	if err != nil {
		return "?"
	}
	if u.Host == "" {
		if u.Scheme != "" {
			return u.Scheme + ":"
		}
		return "?"
	}
	return u.Scheme + "://" + u.Host
}

// accessPage is what the owner has approved: each OAuth client, with the two acts that only narrow access. Every string
// a client chose (its name, its host) goes through t or EscapeString. The script reads data-id and data-scope off the buttons.
func accessPage(lang string, clients []ClientInfo) string {
	var b strings.Builder
	b.WriteString(`<section id="main"><p class="lead">` + t(lang, "accessIntro", nil) + `</p><div id="clients">`)
	if len(clients) == 0 {
		b.WriteString(`<p>` + t(lang, "accessNone", nil) + `</p>`)
	}
	for _, c := range clients {
		kind := "accessLocal"
		if c.Remote {
			kind = "accessCloud"
		}
		used := t(lang, "accessNever", nil)
		if c.LastUsed != "" {
			used = html.EscapeString(shortTime(c.LastUsed))
		}
		id := html.EscapeString(c.ID)
		b.WriteString(`<article class="client"><h2>` + html.EscapeString(c.Name) + `</h2><dl><dt>` + t(lang, kind, nil) + `</dt><dd>` + html.EscapeString(c.Host) +
			`</dd><dt>` + t(lang, "accessScope", nil) + `</dt><dd>` + html.EscapeString(shownScope(c.Scope)) +
			`</dd><dt>` + t(lang, "accessApproved", nil) + `</dt><dd>` + html.EscapeString(shortTime(c.Created)) +
			`</dd><dt>` + t(lang, "accessUsed", nil) + `</dt><dd>` + used + `</dd></dl><div class="row">`)
		for _, s := range []string{ScopeInbox, ScopeRead} {
			if scopeRank(s) < scopeRank(c.Scope) {
				b.WriteString(`<button class="lower" data-id="` + id + `" data-scope="` + s + `">` + t(lang, "accessLower", map[string]string{"scope": s}) + `</button>`)
			}
		}
		b.WriteString(`<button class="revoke crit" data-id="` + id + `">` + t(lang, "accessRevoke", nil) + `</button></div></article>`)
	}
	b.WriteString(`</div><p class="hint">` + t(lang, "accessRaise", nil) + `</p></section>`)
	return page(lang, "access", `<h1>`+t(lang, "accessTitle", nil)+`</h1>`, b.String(), nil)
}

// shownScope is the scope as the connector reads it: anything stored that is not one of the three is read.
func shownScope(s string) string {
	if ValidScope(s) {
		return s
	}
	return ScopeRead
}

// shortTime is an RFC 3339 time as "2006-01-02 15:04"; anything shorter is shown as it is.
func shortTime(s string) string {
	if len(s) >= 16 && s[10] == 'T' {
		return s[:10] + " " + s[11:16]
	}
	return s
}
