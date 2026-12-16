package memory

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

const (
	// CheckedStaleDays is how many days a page may go since its `checked` day before it is offered for a new check: about
	// a quarter, long enough that a page checked this season is left alone, short enough that a fact which changes
	// each year (a price, a version, an address) is looked at before it is quoted wrong.
	CheckedStaleDays = 120
	// ExpiredRecentDays is how far back session_start looks for a page whose `until` has passed: older ones are in
	// memory_list what=due for whoever asks, but are not raised at every start.
	ExpiredRecentDays = 30
)

// DueExpired is a page whose `until` day has passed.
type DueExpired struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Until string `json:"until"`
}

// DueCheck is a page to check again: its `checked` day is older than CheckedStaleDays, or it has an https origin and
// was never checked (Days is then 0 and Checked is empty).
type DueCheck struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Checked string `json:"checked,omitempty"`
	Origin  string `json:"origin,omitempty"`
	Days    int    `json:"days,omitempty"`
}

// Due is the pages whose standing asks for a look, most overdue first: Expired by the oldest `until`, ToCheck with the
// never-checked pages first, then by the days since the check.
type Due struct {
	Expired []DueExpired
	ToCheck []DueCheck
}

// Due reads the live pages under prefix once (tasks left out; a cheap filter keeps the page text of pages that state none
// of the three keys out of the parse) and sorts them by how late they are. today is YYYY-MM-DD, the account's day.
func (s *Store) Due(ctx context.Context, prefix, today string) (Due, error) {
	d := Due{Expired: []DueExpired{}, ToCheck: []DueCheck{}}
	now, err := time.Parse(dayLayout, today)
	if err != nil {
		return d, err
	}
	rows, err := s.db.QueryContext(ctx, `select path, title, body from docs where deleted = 0 and path not like 'tasks/%'
		and path like ? escape '\' and (body like '%until:%' or body like '%checked:%' or body like '%origin:%')`, likePrefix(prefix))
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var path, title, body string
		if err := rows.Scan(&path, &title, &body); err != nil {
			return d, err
		}
		f := FactsOf(body)
		if u := f.ExpiredOn(today); u != "" {
			d.Expired = append(d.Expired, DueExpired{path, title, u})
		}
		switch {
		case f.Checked != "":
			c, _ := time.Parse(dayLayout, f.Checked)
			if days := int(now.Sub(c).Hours() / 24); days > CheckedStaleDays {
				d.ToCheck = append(d.ToCheck, DueCheck{path, title, f.Checked, f.Origin, days})
			}
		case strings.HasPrefix(f.Origin, "https://"):
			d.ToCheck = append(d.ToCheck, DueCheck{Path: path, Title: title, Origin: f.Origin})
		}
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	slices.SortFunc(d.Expired, func(a, b DueExpired) int { return cmp.Or(cmp.Compare(a.Until, b.Until), cmp.Compare(a.Path, b.Path)) })
	slices.SortFunc(d.ToCheck, func(a, b DueCheck) int {
		// a page never checked is the most overdue; the day is the same text as the number, so it sorts the same way
		return cmp.Or(cmp.Compare(a.Checked, b.Checked), cmp.Compare(a.Path, b.Path))
	})
	return d, nil
}
