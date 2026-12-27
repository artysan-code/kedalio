package memory

import (
	"context"
	"database/sql"
	"time"

	"kedalio/core/db"
)

// moveMigrations are the tables of recorded moves. They have a name of their own (see Migrate), never a step of the
// memory's: the release before them still starts on a database that has them, and ignores them.
var moveMigrations = []string{
	// a move: the page at path was begun at rev by moving from_path as it was at from_rev
	`create table moves (
  path text not null, rev integer not null, from_path text not null, from_rev integer not null, at text not null,
  primary key (path, rev));`}

func migrateMoves(ctx context.Context, sqldb *sql.DB) error {
	return db.Migrate(ctx, sqldb, "memory_moves", moveMigrations)
}

// RecordMove says that the page at path began at rev as the page at fromPath at fromRev, moved. LineAuthors follows
// only moves recorded here: a likeness of text is not proof.
func (s *Store) RecordMove(ctx context.Context, path string, rev int, fromPath string, fromRev int) error {
	_, err := s.db.ExecContext(ctx, "insert or replace into moves (path, rev, from_path, from_rev, at) values (?, ?, ?, ?, ?)",
		path, rev, fromPath, fromRev, s.stamp())
	return err
}

type recordedMove struct {
	fromPath string
	fromRev  int
}

// movesInto is the recorded moves that began a page's revisions, by rev.
func (s *Store) movesInto(ctx context.Context, path string) (map[int]recordedMove, error) {
	rows, err := s.db.QueryContext(ctx, "select rev, from_path, from_rev from moves where path = ?", path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]recordedMove{}
	for rows.Next() {
		var rev int
		var m recordedMove
		if err := rows.Scan(&rev, &m.fromPath, &m.fromRev); err != nil {
			return nil, err
		}
		out[rev] = m
	}
	return out, rows.Err()
}

// LineAuthors tells, for each non-empty line of a page as it is now, who wrote it and on what day, from the last
// AuthorsMaxRevisions revisions. A line that only moved, or changed in its list mark, spacing or «(inferred)» mark,
// keeps its first author. A page that was moved is followed back through the old path only by a recorded move. A line
// older than what could be read, or that came with a move nobody recorded, is unknown, with the day it is first seen.
// Two revisions are in memory at a time.
func (s *Store) LineAuthors(ctx context.Context, path string) (*LineAuthorsResult, error) {
	p, err := CleanPath(path)
	if err != nil {
		return nil, err
	}
	res := &LineAuthorsResult{}
	var all []authorStep
	moved := map[[2]any]bool{} // (path, rev) of the steps that began with a recorded move
	cur, upTo := p, 0
	for hop := 0; ; hop++ {
		room := AuthorsMaxRevisions - len(all)
		seg, err := s.authorSegment(ctx, cur, upTo, room+1)
		if err != nil {
			return nil, err
		}
		more := len(seg) > room
		if more {
			seg = seg[len(seg)-room:]
		}
		if hop > 0 && len(seg) == 0 {
			// the old page's revisions are gone: what the move brought is not known
			all[0].gap = true
		}
		mv, err := s.movesInto(ctx, cur)
		if err != nil {
			return nil, err
		}
		// a move replaces what the path held: what came before the last one is another page's life
		for i := len(seg) - 1; i > 0; i-- {
			if _, ok := mv[seg[i].Rev]; ok {
				seg, more = seg[i:], false
				break
			}
		}
		res.More = res.More || more
		follow := false
		var next recordedMove
		for i := range seg {
			m, ok := mv[seg[i].Rev]
			if !ok {
				continue
			}
			moved[[2]any{cur, seg[i].Rev}] = true
			// the lines a move brought are the old page's: from its revisions when they can be read, else unknown
			seg[i].gap = true
			if i == 0 && !res.More && len(all)+len(seg) < AuthorsMaxRevisions && hop < 5 {
				follow, next = true, m
				seg[i].gap = false
			} else if i == 0 {
				res.More = true
			}
		}
		all = append(append([]authorStep{}, seg...), all...)
		if !follow {
			break
		}
		if res.MovedFrom == "" {
			res.MovedFrom = next.fromPath
		}
		cur, upTo = next.fromPath, next.fromRev+1
	}
	firstGap := res.More || len(all) > 0 && all[0].Rev != 1
	if len(all) > 0 && all[0].gap {
		firstGap = true
	}
	// a revision that began a page with no recorded move, with the same text as a page removed at that moment, may be
	// a move from before moves were recorded: it is not known to be new
	for i := range all {
		st := &all[i]
		if st.Op != OpWrite || moved[[2]any{st.Path, st.Rev}] || i > 0 && all[i-1].Op != OpDelete {
			continue
		}
		if i == 0 && st.Rev != 1 {
			continue
		}
		if s.removedNear(ctx, st.Revision) {
			st.gap = true
			res.UnrecordedMove = true
		}
	}
	res.Compared = len(all)
	var lines []tagged
	seen := map[string]origin{} // who wrote each line the page ever had, for a version that is put back
	for i, st := range all {
		fresh := origin{by: st.By, at: st.At, rev: st.Rev, path: st.Path}
		if st.Op == OpDelete {
			lines = nil
			continue
		}
		r, err := s.Revision(ctx, st.Path, st.Rev)
		if err != nil {
			return nil, err
		}
		if r == nil {
			lines = advance(lines, "", fresh, true)
			continue
		}
		back := st.Op == OpRestore
		lines = advance(lines, r.Body, fresh, st.gap || back || i == 0 && firstGap)
		for j := range lines {
			if from, ok := seen[lines[j].key]; ok && back && lines[j].from.unknown {
				lines[j].from = from
			}
			seen[lines[j].key] = lines[j].from
		}
	}
	for _, l := range lines {
		la := LineAuthor{Text: l.text, By: l.from.by, At: l.from.at, Day: stampDay(l.from.at), Rev: l.from.rev, Unknown: l.from.unknown}
		if l.from.path != p {
			la.Path = l.from.path
		}
		res.Lines = append(res.Lines, la)
	}
	return res, nil
}

// WrittenBy is every author the page ever had, at its path and at those it was moved from, however long ago: for a line
// LineAuthors has no author for, whose it could be.
func (s *Store) WrittenBy(ctx context.Context, path string) ([]string, error) {
	p, err := CleanPath(path)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `with recursive was(path) as (select ? union select m.from_path from moves m join was on m.path = was.path)
select distinct r.by from revisions r join was on r.path = was.path`, p)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var by string
		if err := rows.Scan(&by); err != nil {
			return nil, err
		}
		out = append(out, by)
	}
	return out, rows.Err()
}

// authorSegment is the last limit revisions of a path (only those before rev upTo when it is above 0), oldest first,
// without their bodies.
func (s *Store) authorSegment(ctx context.Context, path string, upTo, limit int) ([]authorStep, error) {
	q := "select path, rev, at, by, op from revisions where path = ?"
	args := []any{path}
	if upTo > 0 {
		q += " and rev < ?"
		args = append(args, upTo)
	}
	rows, err := s.db.QueryContext(ctx, q+" order by rev desc limit ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []authorStep
	for rows.Next() {
		var r Revision
		if err := rows.Scan(&r.Path, &r.Rev, &r.At, &r.By, &r.Op); err != nil {
			return nil, err
		}
		out = append(out, authorStep{Revision: r})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	for i := 1; i < len(out); i++ {
		out[i].gap = out[i].Rev != out[i-1].Rev+1
	}
	return out, nil
}

// movedWithin is how near in time a removal of the same text makes a page's first revision look like a move.
const movedWithin = 10 * time.Second

// removedNear is whether another page, with the very text of this revision, was removed within movedWithin of it.
func (s *Store) removedNear(ctx context.Context, first Revision) bool {
	const layout = "2006-01-02T15:04:05.000Z"
	t, err := time.Parse(layout, first.At)
	if err != nil {
		return false
	}
	rows, err := s.db.QueryContext(ctx,
		"select path, rev from revisions where op = 'delete' and at >= ? and at <= ? and path <> ? and rev > 1",
		t.Add(-movedWithin).UTC().Format(layout), t.Add(movedWithin).UTC().Format(layout), first.Path)
	if err != nil {
		return false
	}
	type cand struct {
		path string
		rev  int
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if rows.Scan(&c.path, &c.rev) == nil {
			cands = append(cands, c)
		}
	}
	rows.Close()
	if len(cands) == 0 {
		return false
	}
	me, err := s.Revision(ctx, first.Path, first.Rev)
	if err != nil || me == nil {
		return false
	}
	for _, c := range cands {
		if prev, err := s.Revision(ctx, c.path, c.rev-1); err == nil && prev != nil && prev.Op != OpDelete && prev.Body == me.Body {
			return true
		}
	}
	return false
}
