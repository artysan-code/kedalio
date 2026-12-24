package identity

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Pair codes (ADR 0014): the server gives the code (`kedalio-core pair`) and the owner types it in the page their app
// opened; only that browser gets the redirect. Nothing is approved from elsewhere and nothing waits in a public queue.
// A code is a bearer key while it lives, so it is single use, lives minutes, is stored hashed and is never logged.
//
// The rows are in the approvals table, under purposes and a state of their own: a row an older version made (a code a
// page showed, pending or approved) is read by nothing here, because a stranger who opened the page before the upgrade
// knows its code.
//
// Once there is a passkey there are no codes (ADR 0013).

// PairTTL is how long a pair code lives: the owner has to type it in a page already open.
const PairTTL = 10 * time.Minute

// Purposes of a pair code.
const (
	// PurposePair connects the client whose sign-in page it is typed in.
	PurposePair = "pair"
	// PurposePairPasskey makes the first passkey, at /setup.
	PurposePairPasskey = "pair-passkey"
)

// The states of a pair code. A code is live until it is typed (done; waiting while the browser makes the passkey),
// replaced by a newer one, or voided by a passkey.
const (
	pairLive     = "live"
	pairWaiting  = "waiting"
	pairDone     = "done"
	pairReplaced = "replaced"
	pairVoid     = "void"
)

// Why a code was not taken. The page names each one (pages.go).
var (
	ErrPairUnknown    = errors.New("that code is not right")
	ErrPairExpired    = errors.New("the code expired")
	ErrPairUsed       = errors.New("the code was already used")
	ErrPairReplaced   = errors.New("the code was replaced by a newer one")
	ErrPairVoided     = errors.New("the code was voided by a passkey")
	ErrPairForPasskey = errors.New("the code is for making a passkey, at /setup")
	ErrPairForClient  = errors.New("the code is for connecting an app, not for making a passkey")
)

// PairCode is a new code. ID is how its maker asks what became of it: the hash of the code, which opens nothing.
type PairCode struct {
	Code, ID string
	Expires  time.Time
}

// NewPairCode makes the one live code of its purpose: the earlier ones stop working in the same transaction. scope is
// the most the client it connects may get.
func (a *Auth) NewPairCode(ctx context.Context, purpose, scope string) (PairCode, error) {
	return a.newPairCode(ctx, purpose, scope, "")
}

// NewPairCodeFor is a pair code the owner gives to somebody else, to connect an app of theirs: the client is named after
// them («Claude · Marta»), so that what it writes says whose it is. The name gives no right.
func (a *Auth) NewPairCodeFor(ctx context.Context, scope, person string) (PairCode, error) {
	p := strings.Join(strings.Fields(person), " ")
	if !personRe.MatchString(p) {
		return PairCode{}, errors.New("a name of up to 40 letters, digits, spaces, dots, apostrophes and dashes")
	}
	return a.newPairCode(ctx, PurposePair, scope, p)
}

// personMark parts an app's own name from the person's it was connected for. An app cannot bring one of its own: what
// follows it in the name it registered with is cut when a code connects it.
const personMark = " · "

var personRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{M}\p{N} .'’-]{0,39}$`)

// namedFor is an app's name with the person it is for, "" for the owner's own.
func namedFor(app, person string) string {
	app, _, _ = strings.Cut(app, strings.TrimSpace(personMark))
	if app = strings.TrimSpace(app); app == "" {
		app = "client"
	}
	if person == "" {
		return app
	}
	return app + personMark + person
}

func (a *Auth) newPairCode(ctx context.Context, purpose, scope, person string) (PairCode, error) {
	if purpose != PurposePair && purpose != PurposePairPasskey {
		return PairCode{}, errors.New("unknown pair purpose")
	}
	if !ValidScope(scope) {
		return PairCode{}, errors.New("scope is read, inbox or full")
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return PairCode{}, err
	}
	defer tx.Rollback()
	// the transaction holds the write lock from its start (db.Open): no passkey can appear before the commit
	if has, err := hasPasskey(ctx, tx); err != nil {
		return PairCode{}, err
	} else if has {
		return PairCode{}, ErrPasskeyOnly
	}
	now := a.now()
	// waiting too: a passkey code already typed, maybe by somebody else, must not make the passkey after a new one is asked
	if _, err := tx.ExecContext(ctx, "update approvals set state = ? where purpose = ? and state in (?, ?) and expires > ?",
		pairReplaced, purpose, pairLive, pairWaiting, now.UnixMilli()); err != nil {
		return PairCode{}, err
	}
	code := newApprovalCode()
	norm, _ := normalizeCode(code)
	c := PairCode{Code: code, ID: hash(norm), Expires: now.Add(PairTTL)}
	// waiter is unique and not null; no browser holds this one, only a passkey code gets one that is used
	if _, err := tx.ExecContext(ctx,
		"insert into approvals (hash, waiter, purpose, params, created, expires, state, scope) values (?, ?, ?, ?, ?, ?, ?, ?)",
		c.ID, hash(randomToken(32)), purpose, mustJSON(map[string]string{"for": person}), now.UnixMilli(), c.Expires.UnixMilli(), pairLive, scope); err != nil {
		return PairCode{}, err
	}
	return c, tx.Commit()
}

// lookPair is whether a code could be spent now for purpose, and why not. It only reads: a wrong guess must not take
// the database's write lock (db.Open begins every transaction with it), or guessing would stall every write. What it
// says is checked again by the statement that spends.
func (a *Auth) lookPair(ctx context.Context, code, purpose string) (string, error) {
	if has, err := hasPasskey(ctx, a.db); err != nil {
		return "", err
	} else if has {
		return "", ErrPasskeyOnly
	}
	// what cannot be a code (a 0, an O, a 1, an I or an L among its symbols) is answered without a lookup
	norm, ok := normalizeCode(code)
	if !ok {
		return "", ErrPairUnknown
	}
	id := hash(norm)
	var have, state string
	var expires int64
	err := a.db.QueryRowContext(ctx, "select purpose, state, expires from approvals where hash = ? and purpose in (?, ?)",
		id, PurposePair, PurposePairPasskey).Scan(&have, &state, &expires)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrPairUnknown
	case err != nil:
		return "", err
	case state == pairReplaced:
		return "", ErrPairReplaced
	case state == pairVoid:
		return "", ErrPairVoided
	case state != pairLive:
		return "", ErrPairUsed
	case expires <= a.now().UnixMilli():
		return "", ErrPairExpired
	case have != purpose && have == PurposePairPasskey:
		return "", ErrPairForPasskey
	case have != purpose:
		return "", ErrPairForClient
	}
	return id, nil
}

// Connection is what a pair code gave the browser that typed it.
type Connection struct {
	// Redirect is where to send that browser, with the authorization code.
	Redirect string
	// Scope is what the client has; Narrowed is when that is less than what the page asked.
	Scope    string
	Narrowed bool
}

// ConnectPair spends a pair code on the authorization request params of the page it was typed in. asked is the page's
// choice of scope (empty: everything). The client gets the narrowest of that, the code's ceiling and what it already
// had: typing a code never raises a client.
func (a *Auth) ConnectPair(ctx context.Context, code string, params url.Values, asked, ip, agent string) (Connection, error) {
	if asked == "" {
		asked = ScopeFull
	}
	if !ValidScope(asked) {
		return Connection{}, &InvalidRequestError{"scope is read, inbox or full"}
	}
	for _, v := range params {
		if len(v) > 0 && len(v[0]) > maxParamLen {
			return Connection{}, &InvalidRequestError{"the request is too long"}
		}
	}
	// before the code is touched: a request that cannot be answered must not cost the owner the code
	c, message, err := a.CheckAuthorize(ctx, params)
	if err != nil {
		return Connection{}, err
	}
	if c == nil {
		return Connection{}, &InvalidRequestError{message}
	}
	id, err := a.lookPair(ctx, code, PurposePair)
	if err != nil {
		return Connection{}, err
	}
	out, err := a.spendPair(ctx, id, c.ID, params, asked, cleanLine(ip, 64), cleanLine(agent, maxAgentLen))
	if errors.Is(err, errPairGone) {
		// somebody else spent or replaced it since the look: say which
		if _, why := a.lookPair(ctx, code, PurposePair); why != nil {
			return Connection{}, why
		}
		return Connection{}, ErrPairUsed
	}
	if err != nil {
		return Connection{}, err
	}
	// the core's own record of who used a code (the code is not in it); `pair` is another process
	slog.Info("identity: client connected with a pair code", "client", c.ID, "name", c.Name, "ip", cleanLine(ip, 64), "scope", out.Scope)
	return out, nil
}

// errPairGone is a code that stopped being spendable between the look and the transaction.
var errPairGone = errors.New("the code is no longer live")

// spendPair is the passkey check, the spend, the scope and the authorization code, in one transaction, which holds the
// write lock from its start (db.Open): of two browsers with one code, one finds it spent.
func (a *Auth) spendPair(ctx context.Context, id, client string, params url.Values, asked, ip, agent string) (Connection, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return Connection{}, err
	}
	defer tx.Rollback()
	if has, err := hasPasskey(ctx, tx); err != nil {
		return Connection{}, err
	} else if has {
		return Connection{}, ErrPasskeyOnly
	}
	now := a.now().UnixMilli()
	var ceiling, made string
	err = tx.QueryRowContext(ctx,
		`update approvals set state = ?, client = ?, ip = ?, agent = ?, decided_by = 'pair', decided = ?
		  where hash = ? and purpose = ? and state = ? and expires > ? returning scope, params`,
		pairDone, client, ip, agent, now, id, PurposePair, pairLive, now).Scan(&ceiling, &made)
	if errors.Is(err, sql.ErrNoRows) {
		return Connection{}, errPairGone
	}
	if err != nil {
		return Connection{}, err
	}
	var have, name string
	if err := tx.QueryRowContext(ctx, "select scope, name from oauth_clients where id = ?", client).Scan(&have, &name); err != nil {
		return Connection{}, err
	}
	var forWhom map[string]string
	_ = fromJSON(made, &forWhom) // a code made before this said nothing: the owner's own app
	if n := namedFor(name, forWhom["for"]); n != name {
		if _, err := tx.ExecContext(ctx, "update oauth_clients set name = ? where id = ?", n, client); err != nil {
			return Connection{}, err
		}
	}
	scope := have
	for _, s := range []string{asked, ceiling} {
		if scopeRank(s) < scopeRank(scope) {
			scope = s
		}
	}
	if scope != have {
		if _, err := tx.ExecContext(ctx, "update oauth_clients set scope = ? where id = ?", scope, client); err != nil {
			return Connection{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, "update approvals set scope = ? where hash = ?", scope, id); err != nil {
		return Connection{}, err
	}
	redirect, err := a.issueCode(ctx, tx, params)
	if err != nil {
		return Connection{}, err
	}
	if err := tx.Commit(); err != nil {
		return Connection{}, err
	}
	scope = shownScope(scope)
	return Connection{Redirect: redirect, Scope: scope, Narrowed: scopeRank(scope) < scopeRank(asked)}, nil
}

// PairPasskey spends a passkey code into a waiter only the browser that typed it holds: passkeyAccept takes it once,
// and checks again that there is still no passkey.
func (a *Auth) PairPasskey(ctx context.Context, code, ip, agent string) (string, error) {
	id, err := a.lookPair(ctx, code, PurposePairPasskey)
	if err != nil {
		return "", err
	}
	waiter := randomToken(32)
	now := a.now()
	res, err := a.db.ExecContext(ctx,
		`update approvals set state = ?, waiter = ?, expires = ?, ip = ?, agent = ?, decided_by = 'pair', decided = ?
		  where hash = ? and purpose = ? and state = ? and expires > ? and not exists (select 1 from passkeys)`,
		pairWaiting, hash(waiter), now.Add(challengeTTL).UnixMilli(), cleanLine(ip, 64), cleanLine(agent, maxAgentLen),
		now.UnixMilli(), id, PurposePairPasskey, pairLive, now.UnixMilli())
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		if _, why := a.lookPair(ctx, code, PurposePairPasskey); why != nil {
			return "", why
		}
		return "", ErrPairUsed
	}
	slog.Info("identity: passkey code typed", "ip", cleanLine(ip, 64))
	return waiter, nil
}

// PairUse is what became of a code, for the terminal that made it.
type PairUse struct {
	// Used is a code a browser typed; the rest says who, and is the browser's and the app's own word.
	Used bool
	// Ended is why an unused code cannot be used any more (ErrPairExpired, ErrPairReplaced, ErrPairVoided).
	Ended                error
	ClientID, ClientName string
	Kind, IP, Scope      string
}

// PairStatus reads what became of the code with this ID; it never changes anything.
func (a *Auth) PairStatus(ctx context.Context, id string) (PairUse, error) {
	var u PairUse
	var state, purpose, name, redirects string
	var expires int64
	err := a.db.QueryRowContext(ctx,
		`select p.state, p.purpose, p.expires, p.client, p.ip, p.scope, coalesce(c.name, ''), coalesce(c.redirects, '')
		   from approvals p left join oauth_clients c on c.id = p.client where p.hash = ?`, id).
		Scan(&state, &purpose, &expires, &u.ClientID, &u.IP, &u.Scope, &name, &redirects)
	if errors.Is(err, sql.ErrNoRows) {
		// the core sweeps expired rows
		return PairUse{Ended: ErrPairExpired}, nil
	}
	if err != nil {
		return PairUse{}, err
	}
	switch state {
	case pairLive:
		if expires <= a.now().UnixMilli() {
			u.Ended = ErrPairExpired
		}
	case pairReplaced:
		u.Ended = ErrPairReplaced
	case pairVoid:
		u.Ended = ErrPairVoided
	default:
		u.Used = true
		if purpose == PurposePair {
			var list []string
			_ = fromJSON(redirects, &list)
			u.ClientName = CleanName(name)
			_, u.Kind, _ = describeClient(list)
		}
	}
	return u, nil
}
