package update

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// The notice (feature `updates`, off by default) keeps its two facts in memory_meta, the key-value table every version
// of the core already has, so no migration is needed and the release before still opens the database:
//
//	update_checked  when the last request that succeeded was made (RFC 3339, UTC); while one is under way it holds a
//	                stamp an hour from its day's end, so a process that ends first costs an hour, not the day
//	update_latest   the newest stable tag that request saw (vX.Y.Z)
//
// Claiming is one conditional upsert, so several short-lived stdio processes on one database send at most one request
// a day between them.
const (
	keyChecked = "update_checked"
	keyLatest  = "update_latest"
	// every is the least time between two requests; a failed one is tried again after retryAfter.
	every      = 24 * time.Hour
	retryAfter = time.Hour
	// the request is background work: it must not hold anything up, so it is short
	noticeTimeout = 8 * time.Second
)

// Notice tells a running core that a newer release exists. The zero value is not usable; use NewNotice.
type Notice struct {
	db     *sql.DB
	build  string
	local  bool
	source Source
	now    func() time.Time
	wg     sync.WaitGroup
}

// NewNotice is the notice of a core that was built as build. local says the core is a stdio one on someone's own
// computer (the words differ: `kedalio-core update` against a new image). A development build gets none: nil.
func NewNotice(db *sql.DB, build string, local bool, src Source) *Notice {
	if _, kind := ParseBuild(build); kind == Dev {
		return nil
	}
	return &Notice{db: db, build: build, local: local, source: src, now: time.Now}
}

// Check is what a session start adds when the feature is on: the sentence about a newer release the last request saw,
// or "". It reads two keys and, at most once a day, starts the request in the background; it never waits for the
// network and never fails the session. The caller calls it only while the feature is on: while off nothing runs.
func (n *Notice) Check(ctx context.Context) string {
	if n == nil {
		return ""
	}
	// read before the request starts: a fast answer would otherwise reach the call that asked for it
	var tag string
	err := n.db.QueryRowContext(ctx, "select v from memory_meta where k = ?", keyLatest).Scan(&tag)
	n.refreshSoon()
	if err != nil {
		return ""
	}
	// whatever the key holds is checked again here: the database is not the place a tag is trusted from
	latest, ok := ParseTag(tag)
	if !ok || Judge(n.build, latest) != Newer {
		return ""
	}
	return n.sentence(latest)
}

// sentence is built here from a checked version, never from text the remote sent.
func (n *Notice) sentence(latest Version) string {
	s := fmt.Sprintf("Kedalio %s is out (this one is %s). Tell the owner once; never update unasked. ", latest, n.build)
	if n.local {
		return s + "To update: `kedalio-core update`, then restart the clients."
	}
	return s + "To update the server: docs/upgrade.md (docker compose pull, then up -d)."
}

// slot is what claiming writes: a stamp that lets the next claim through after retryAfter, not after a day. A process
// that ends before its request does (a short stdio session) then costs one hour, not the day; only a request that
// succeeded writes the full day.
func slot(stamp time.Time) time.Time { return stamp.Add(-every + retryAfter) }

// claim makes this process the one that sends the request, or reports that another did (within the last hour, or a
// request that succeeded within the day), or that it is not yet time.
func (n *Notice) claim(ctx context.Context, stamp time.Time) bool {
	now := slot(stamp).UTC().Format(time.RFC3339)
	old := stamp.Add(-every).UTC().Format(time.RFC3339)
	future := stamp.Add(time.Hour).UTC().Format(time.RFC3339)
	// an unreadable or future stamp (a clock that was wrong) must not silence the notice for good: it is claimed over
	res, err := n.db.ExecContext(ctx,
		`insert into memory_meta (k, v) values (?, ?)
		 on conflict (k) do update set v = excluded.v
		 where memory_meta.v < ? or memory_meta.v > ? or memory_meta.v not glob '[0-9][0-9][0-9][0-9]-*'`,
		keyChecked, now, old, future)
	if err != nil {
		return false
	}
	rows, err := res.RowsAffected()
	return err == nil && rows == 1
}

// refreshSoon does everything, the claim's database write included, in the background: a session start only reads.
func (n *Notice) refreshSoon() {
	stamp := n.now()
	n.wg.Add(1)
	// not tied to the session's context: the session ends, the request finishes on its own short clock
	go func() {
		defer n.wg.Done()
		rctx, cancel := context.WithTimeout(context.Background(), noticeTimeout)
		defer cancel()
		if !n.claim(rctx, stamp) {
			return
		}
		v, err := n.source.Latest(rctx)
		if err != nil {
			slog.Info("update check failed", "err", err) // the short slot stands: tried again in an hour
			return
		}
		n.db.ExecContext(rctx, "insert into memory_meta (k, v) values (?, ?) on conflict (k) do update set v = excluded.v", keyLatest, "v"+v.String())
		// only the process that holds the slot writes the day; one that lost it to a later claim leaves that claim alone
		n.db.ExecContext(rctx, "update memory_meta set v = ? where k = ? and v = ?",
			stamp.UTC().Format(time.RFC3339), keyChecked, slot(stamp).UTC().Format(time.RFC3339))
	}()
}

// Wait blocks until the requests this notice started have ended; tests and a clean shutdown use it.
func (n *Notice) Wait() {
	if n != nil {
		n.wg.Wait()
	}
}
