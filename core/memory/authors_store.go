package memory

import (
	"context"
	"time"
)

// LineAuthors tells, for each non-empty line of a page as it is now, who wrote it and on what day, from the last
// AuthorsMaxRevisions revisions. A line that only moved, or changed in its list mark, spacing or «(inferred)» mark,
// keeps its first author. A page that was moved is followed back through the old path when exactly one removed page
// had the same text at the move. A line older than what could be read is unknown, with the day it is first seen.
func (s *Store) LineAuthors(ctx context.Context, path string) (*LineAuthorsResult, error) {
	p, err := CleanPath(path)
	if err != nil {
		return nil, err
	}
	res := &LineAuthorsResult{}
	var all []authorStep
	cur, upTo, firstGap := p, 0, false
	for hop := 0; ; hop++ {
		room := AuthorsMaxRevisions - len(all)
		seg, err := s.authorSegment(ctx, cur, upTo, room+1)
		if err != nil {
			return nil, err
		}
		if len(seg) > room {
			res.More = true
			seg = seg[len(seg)-room:]
		}
		all = append(append([]authorStep{}, seg...), all...)
		if len(seg) == 0 || res.More || len(all) >= AuthorsMaxRevisions || seg[0].Rev != 1 {
			firstGap = res.More || len(seg) > 0 && seg[0].Rev != 1
			break
		}
		old, delRev, ok, err := s.movedFrom(ctx, seg[0].Revision)
		if err != nil {
			return nil, err
		}
		if !ok {
			res.StartsAtMove = s.nearDelete(ctx, seg[0].Revision)
			break
		}
		if hop >= 5 {
			firstGap, res.StartsAtMove = true, true
			break
		}
		if res.MovedFrom == "" {
			res.MovedFrom = old
		}
		cur, upTo = old, delRev
	}
	res.Compared = len(all)
	for _, l := range blameSteps(all, firstGap) {
		la := LineAuthor{Text: l.text, By: l.from.by, Day: l.from.day, Rev: l.from.rev, Unknown: l.from.unknown}
		if l.from.path != p {
			la.Path = l.from.path
		}
		res.Lines = append(res.Lines, la)
	}
	return res, nil
}

// authorSegment is the last limit revisions of a path (only those before rev upTo when it is above 0), oldest first.
func (s *Store) authorSegment(ctx context.Context, path string, upTo, limit int) ([]authorStep, error) {
	q := "select path, rev, at, by, op, body from revisions where path = ?"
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
		if err := rows.Scan(&r.Path, &r.Rev, &r.At, &r.By, &r.Op, &r.Body); err != nil {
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

// deletesNear are the removals by the same author within movedWithin after a page's first revision: what a move
// leaves behind (path and rev of each).
func (s *Store) deletesNear(ctx context.Context, first Revision) ([][2]any, error) {
	t, err := time.Parse("2006-01-02T15:04:05.000Z", first.At)
	if err != nil {
		return nil, nil
	}
	end := t.Add(movedWithin).UTC().Format("2006-01-02T15:04:05.000Z")
	rows, err := s.db.QueryContext(ctx,
		"select path, rev from revisions where op = 'delete' and by = ? and at >= ? and at <= ? and path <> ? and rev > 1",
		first.By, first.At, end, first.Path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]any
	for rows.Next() {
		var p string
		var r int
		if err := rows.Scan(&p, &r); err != nil {
			return nil, err
		}
		out = append(out, [2]any{p, r})
	}
	return out, rows.Err()
}

func (s *Store) nearDelete(ctx context.Context, first Revision) bool {
	d, err := s.deletesNear(ctx, first)
	return err == nil && len(d) > 0
}

// movedFrom is the page this one was moved from, when exactly one removed page, removed by the same author just after
// this one's first revision, held that very text before its removal. delRev is the removal's revision.
func (s *Store) movedFrom(ctx context.Context, first Revision) (path string, delRev int, ok bool, err error) {
	if first.Op != OpWrite || first.Body == "" {
		return "", 0, false, nil
	}
	cands, err := s.deletesNear(ctx, first)
	if err != nil {
		return "", 0, false, err
	}
	n := 0
	for _, c := range cands {
		prev, err := s.Revision(ctx, c[0].(string), c[1].(int)-1)
		if err != nil {
			return "", 0, false, err
		}
		if prev != nil && prev.Op != OpDelete && prev.Body == first.Body {
			path, delRev = c[0].(string), c[1].(int)
			n++
		}
	}
	return path, delRev, n == 1, nil
}
