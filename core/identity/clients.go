package identity

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"
)

// ClientInfo is a registered OAuth client as the owner sees it in `kedalio-core clients list`. Never a token value.
type ClientInfo struct {
	ID, Name string
	// Host is the host of the client's first redirect that is not on this machine, else its first redirect's.
	Host string
	// Remote is a cloud client (see ClientOf).
	Remote bool
	// Created and LastUsed are RFC 3339 times; LastUsed is empty when no token of the client was ever used.
	Created, LastUsed string
	// Active is its tokens that are neither revoked nor expired.
	Active int
	// Scope is what it may use: read, inbox or full (as stored; the connector treats anything else as read).
	Scope string
}

// Clients lists the registered clients, newest first.
func (a *Auth) Clients(ctx context.Context) ([]ClientInfo, error) {
	return a.clients(ctx, "")
}

// ApprovedClients lists the clients the owner let in (an approval decided yes, or a token issued), newest first. Anyone can
// register a client with a name of their choosing, so the access page must not show one that was never approved.
func (a *Auth) ApprovedClients(ctx context.Context) ([]ClientInfo, error) {
	return a.clients(ctx, `where exists (select 1 from tokens t where t.client = c.id)
	    or exists (select 1 from approvals p where p.client = c.id and p.state in ('approved', 'done'))`)
}

func (a *Auth) clients(ctx context.Context, where string) ([]ClientInfo, error) {
	rows, err := a.db.QueryContext(ctx,
		`select c.id, c.name, c.redirects, c.created,
		        coalesce((select max(used) from tokens t where t.client = c.id), ''),
		        (select count(*) from tokens t where t.client = c.id and t.revoked = 0 and t.expires > ?), c.scope
		   from oauth_clients c `+where+` order by c.created desc, c.id`, a.now().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClientInfo
	for rows.Next() {
		var c ClientInfo
		var redirects string
		if err := rows.Scan(&c.ID, &c.Name, &redirects, &c.Created, &c.LastUsed, &c.Active, &c.Scope); err != nil {
			return nil, err
		}
		c.Name = strings.Map(func(r rune) rune {
			if unsafeRune(r) {
				return -1
			}
			return r
		}, c.Name)
		var list []string
		if fromJSON(redirects, &list) != nil {
			list = nil
		}
		c.Remote = isRemote(list)
		c.Host = redirectHost(list)
		out = append(out, c)
	}
	return out, rows.Err()
}

// redirectHost is the host of the first redirect that is not on this machine, else of the first redirect.
func redirectHost(redirects []string) string {
	host := ""
	for _, r := range redirects {
		if u, err := url.Parse(r); err == nil && (host == "" || !isLoopbackHost(host)) {
			host = u.Hostname()
			if !isLoopbackHost(host) {
				break
			}
		}
	}
	return host
}

// SetClientScope changes what a registered client may use, for its tokens already issued too (the scope is read on every
// call). It is whether the client exists. Only the owner's own acts call it: the CLI, and later the access page.
func (a *Auth) SetClientScope(ctx context.Context, id, scope string) (bool, error) {
	if !ValidScope(scope) {
		return false, errors.New("scope is read, inbox or full")
	}
	res, err := a.db.ExecContext(ctx, "update oauth_clients set scope = ? where id = ?", scope, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ErrNotLower is a request to lower a scope that would keep or raise it.
var ErrNotLower = errors.New("a scope can only be lowered here")

// LowerClientScope narrows a registered client to scope, which must be a valid scope narrower than the one stored. It is
// the only scope change a session alone may make (the access page): raising stays with SetClientScope and the step-up.
// The check and the update are one transaction, so two requests cannot swap a narrow scope for a wide one. It is whether
// the client exists.
func (a *Auth) LowerClientScope(ctx context.Context, id, scope string) (bool, error) {
	if !ValidScope(scope) {
		return true, ErrNotLower
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var cur string
	if err := tx.QueryRowContext(ctx, "select scope from oauth_clients where id = ?", id).Scan(&cur); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if scopeRank(scope) >= scopeRank(cur) {
		return true, ErrNotLower
	}
	if _, err := tx.ExecContext(ctx, "update oauth_clients set scope = ? where id = ?", scope, id); err != nil {
		return true, err
	}
	return true, tx.Commit()
}

// RevokeClient ends all of a client's access at once and forgets it: its tokens and codes are deleted, so an access
// token is refused on the next call and a refresh token buys nothing, and the client has to register again and be
// approved again. It is whether the client existed.
func (a *Auth) RevokeClient(ctx context.Context, id string) (bool, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	for _, q := range []string{"delete from tokens where client = ?", "delete from oauth_codes where client = ?",
		"delete from approvals where client = ?"} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return false, err
		}
	}
	res, err := tx.ExecContext(ctx, "delete from oauth_clients where id = ?", id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, tx.Commit()
}
