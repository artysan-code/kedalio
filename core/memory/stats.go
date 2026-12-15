package memory

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	"kedalio/core/frontmatter"
	"kedalio/core/memory/search"
)

// AreaStat is one top folder: how many pages and words it holds, and of which kinds.
type AreaStat struct {
	Area  string         `json:"area"`
	Pages int            `json:"pages"`
	Words int            `json:"words"`
	Kinds map[string]int `json:"kinds,omitempty"`
}

// PageSize is a page and its length.
type PageSize struct {
	Path  string `json:"path"`
	Words int    `json:"words"`
}

// WeekStat is one week (Monday, UTC) of growth: pages first written in it and revisions made in it.
type WeekStat struct {
	Week      string `json:"week"`
	Pages     int    `json:"pages"`
	Revisions int    `json:"revisions"`
}

// Stats is the memory in numbers: what memory_list what=stats and `kedalio-core stats` answer. Numbers and paths
// only, never a page's text. Tasks are not pages here, they are counted apart.
type Stats struct {
	Pages         int            `json:"pages"`
	Words         int            `json:"words"`
	Tasks         int            `json:"tasks"`
	Areas         []AreaStat     `json:"areas"`
	AreasMore     int            `json:"areas_more,omitempty"`
	Kinds         map[string]int `json:"kinds"`
	Collections   int            `json:"collections"`
	Documents     int            `json:"documents"`
	DatabaseBytes int64          `json:"database_bytes"`
	Largest       []PageSize     `json:"largest"`
	Weeks         []WeekStat     `json:"weeks"`
}

const (
	// StatsLargest is how many of the longest pages Stats names.
	StatsLargest = 10
	// StatsWeeks is how many weeks of growth Stats gives, the current one last.
	StatsWeeks = 12
	// StatsAreas is how many areas (top folders) Stats lists, the biggest first.
	StatsAreas = 20
	noKind     = "none"
	rootArea   = "(root)"
)

// StatsLimits says how much of each list Stats gives; a zero field is the default (StatsAreas, StatsLargest, StatsWeeks).
type StatsLimits struct{ Areas, Largest, Weeks int }

func (l StatsLimits) withDefaults() StatsLimits {
	for _, f := range []struct {
		v   *int
		def int
	}{{&l.Areas, StatsAreas}, {&l.Largest, StatsLargest}, {&l.Weeks, StatsWeeks}} {
		if *f.v <= 0 {
			*f.v = f.def
		}
	}
	return l
}

// WeekStart is the Monday, 00:00 UTC, of the week t falls in.
func WeekStart(t time.Time) time.Time {
	t = t.UTC()
	back := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day()-back, 0, 0, 0, 0, time.UTC)
}

// weekCounts adds each stamp (the store's «2006-01-02T15:04:05.000Z») to its week among the weeks ending with now's;
// a stamp outside them, or one that does not parse, is not counted.
func weekCounts(stamps []string, now time.Time, weeks int) []int {
	first := WeekStart(now).AddDate(0, 0, -7*(weeks-1))
	out := make([]int, weeks)
	for _, st := range stamps {
		t, err := time.Parse(time.RFC3339Nano, st)
		if err != nil {
			continue
		}
		if i := int(WeekStart(t).Sub(first).Hours() / (24 * 7)); i >= 0 && i < weeks && !t.Before(first) {
			out[i]++
		}
	}
	return out
}

// pageWords is the words of a page body, its front matter left out.
func pageWords(body string) int {
	return len(healthWord.FindAllString(frontmatter.Text(body), -1))
}

// areaOf is the top folder of a path.
func areaOf(path string) string {
	if a, _, ok := strings.Cut(path, "/"); ok {
		return a
	}
	return rootArea
}

// Stats counts the live pages per area and kind, the database's size, the longest pages and the weeks' growth, in one
// read of the live pages and two of the revisions of the recent weeks, all inside one read transaction so that the
// numbers belong to one moment. Weeks are Monday-based and in UTC (WeekStart), the current week last. The areas are the
// StatsAreas biggest, AreasMore counts the rest. It does not look into collections' documents beyond counting them:
// ix may be nil.
//
// What it reads from the pages is kept until a write changes them (or the week turns, or the limits differ), as the
// resolver and LivePages are, so a client that asks again between writes costs nothing. The answer shares its slices
// and maps with the kept one: callers only read it.
func (s *Store) Stats(ctx context.Context, ix *search.Index, lim StatsLimits) (Stats, error) {
	lim = lim.withDefaults()
	ver, week := s.graphStamp(ctx), WeekStart(s.now()).Format("2006-01-02")
	s.graphMu.Lock()
	hit := s.statsHit
	s.graphMu.Unlock()
	st := hit.st
	if !hit.ok || hit.ver != ver || hit.lim != lim || hit.week != week {
		var err error
		if st, err = s.readStats(ctx, lim); err != nil {
			return st, err
		}
		s.graphMu.Lock()
		s.statsHit.ver, s.statsHit.lim, s.statsHit.week, s.statsHit.st, s.statsHit.ok = ver, lim, week, st, true
		s.graphMu.Unlock()
	}
	// the collections are another table's: counted again each time, it reads no page
	if ix != nil {
		cols, err := ix.Collections(ctx)
		if err != nil {
			return st, err
		}
		st.Collections, st.Documents = len(cols), 0
		for _, c := range cols {
			st.Documents += c.Documents
		}
	}
	return st, nil
}

// readStats is Stats's read of the pages and the revisions.
func (s *Store) readStats(ctx context.Context, lim StatsLimits) (Stats, error) {
	s.statsReads.Add(1)
	st := Stats{Areas: []AreaStat{}, Kinds: map[string]int{}, Largest: []PageSize{}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return st, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "select path, body, coalesce(kind, '') from docs where deleted = 0 order by path")
	if err != nil {
		return st, err
	}
	areas := map[string]*AreaStat{}
	var sizes []PageSize
	for rows.Next() {
		var path, body, kind string
		if err := rows.Scan(&path, &body, &kind); err != nil {
			rows.Close()
			return st, err
		}
		if strings.HasPrefix(path, "tasks/") {
			st.Tasks++
			continue
		}
		if kind == "" {
			kind = noKind
		}
		n := pageWords(body)
		a := areas[areaOf(path)]
		if a == nil {
			a = &AreaStat{Area: areaOf(path), Kinds: map[string]int{}}
			areas[a.Area] = a
		}
		a.Pages, a.Words, a.Kinds[kind] = a.Pages+1, a.Words+n, a.Kinds[kind]+1
		st.Pages, st.Words, st.Kinds[kind] = st.Pages+1, st.Words+n, st.Kinds[kind]+1
		sizes = append(sizes, PageSize{path, n})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return st, err
	}
	for _, a := range areas {
		st.Areas = append(st.Areas, *a)
	}
	sort.Slice(st.Areas, func(i, j int) bool {
		if st.Areas[i].Pages != st.Areas[j].Pages {
			return st.Areas[i].Pages > st.Areas[j].Pages
		}
		return st.Areas[i].Area < st.Areas[j].Area
	})
	if len(st.Areas) > lim.Areas {
		st.AreasMore, st.Areas = len(st.Areas)-lim.Areas, st.Areas[:lim.Areas]
	}
	sort.SliceStable(sizes, func(i, j int) bool { return sizes[i].Words > sizes[j].Words })
	st.Largest = append(st.Largest, sizes[:min(len(sizes), lim.Largest)]...)

	var pageCount, pageSize int64
	if err := tx.QueryRowContext(ctx, "pragma page_count").Scan(&pageCount); err != nil {
		return st, err
	}
	if err := tx.QueryRowContext(ctx, "pragma page_size").Scan(&pageSize); err != nil {
		return st, err
	}
	st.DatabaseBytes = pageCount * pageSize

	now := s.now()
	since := WeekStart(now).AddDate(0, 0, -7*(lim.Weeks-1)).Format("2006-01-02T15:04:05.000Z")
	created, err := stamps(ctx, tx, `select r.at from revisions r join docs d on d.path = r.path and d.deleted = 0
		where r.rev = 1 and r.at >= ? and r.path not like 'tasks/%'`, since)
	if err != nil {
		return st, err
	}
	revised, err := stamps(ctx, tx, "select at from revisions where at >= ? and path not like 'tasks/%'", since)
	if err != nil {
		return st, err
	}
	pages, revs := weekCounts(created, now, lim.Weeks), weekCounts(revised, now, lim.Weeks)
	first := WeekStart(now).AddDate(0, 0, -7*(lim.Weeks-1))
	st.Weeks = make([]WeekStat, lim.Weeks)
	for i := range st.Weeks {
		st.Weeks[i] = WeekStat{first.AddDate(0, 0, 7*i).Format("2006-01-02"), pages[i], revs[i]}
	}

	// the transaction ends here: a database with one connection (the tests') would otherwise wait on itself
	if err := tx.Commit(); err != nil {
		return st, err
	}
	return st, nil
}

func stamps(ctx context.Context, tx *sql.Tx, q string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var at string
		if err := rows.Scan(&at); err != nil {
			return nil, err
		}
		out = append(out, at)
	}
	return out, rows.Err()
}
