package tasks

import (
	"context"
	"sort"
	"strings"
)

// Reminder is an open task about a page that a recall has just answered with: it comes back with the answer so that the
// task is not forgotten while its subject is talked about.
type Reminder struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Status string   `json:"status"`
	Due    string   `json:"due,omitempty"`
	About  []string `json:"about"`
}

// maxReminderPages bounds the pages one query looks at (a recall answers with a handful).
const maxReminderPages = 40

// Reminders are at most max of the open tasks (todo, doing, waiting; not snoozed) whose `about` names one of the pages
// (paths as a recall returns them): the ones with a day first, the earliest (so the overdue) before the later, then the
// others by id. A task that is itself among the pages is a reminder only when its day is today or past: otherwise the
// answer has it already. None: nil. One indexed query; the task pages are read only for the few that are kept.
func (b *Book) Reminders(ctx context.Context, pages []string, max int) ([]Reminder, error) {
	shown := map[string]bool{}
	var keys []any
	seen := map[string]bool{}
	for _, p := range pages {
		if id := TaskIDOf(p); id != "" {
			shown[id] = true
			continue
		}
		if k := nameKey(p); k != "" && !seen[k] && len(keys) < maxReminderPages {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 || max <= 0 {
		return nil, nil
	}
	rows, err := b.DB.QueryContext(ctx,
		`select i.id, i.title, i.status, coalesce(i.due, ''), r.target
		 from task_rels r join task_index i on i.id = r.id
		 where r.rel = 'about' and r.kind = 'page' and r.key in (?`+strings.Repeat(",?", len(keys)-1)+`) and i.grp != 'closed'
		 order by i.id, r.target`, keys...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []Reminder
	at := map[string]int{}
	for rows.Next() {
		var r Reminder
		var target string
		if err := rows.Scan(&r.ID, &r.Title, &r.Status, &r.Due, &target); err != nil {
			return nil, err
		}
		i, ok := at[r.ID]
		if !ok {
			i = len(found)
			at[r.ID] = i
			found = append(found, r)
		}
		found[i].About = append(found[i].About, target)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	today := DayOf(b.now(), b.Zone)
	sort.SliceStable(found, func(i, j int) bool {
		a, c := found[i], found[j]
		if (a.Due == "") != (c.Due == "") {
			return a.Due != ""
		}
		if a.Due != c.Due {
			return a.Due < c.Due
		}
		return a.ID < c.ID
	})
	var out []Reminder
	for _, r := range found {
		if len(out) == max {
			break
		}
		if shown[r.ID] && (r.Due == "" || r.Due > today) {
			continue
		}
		t, err := b.get(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		// the «looked at, fine until» of the stalled ones, by the task's own fields only: a log line does not end it here
		if t != nil && t.Snooze != "" && t.Snooze >= today && !(t.SnoozedAt != "" && t.Updated > t.SnoozedAt) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}
