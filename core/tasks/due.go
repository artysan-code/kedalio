package tasks

import (
	"context"
	"slices"
)

// Due is an open task that has a due day, as much of it as the calendar feed may tell.
type Due struct {
	ID, Title, Day, Time string
}

// OpenDue is the owner's own open tasks (todo, doing, waiting, snoozed) with a due day from `from` to `to` (both
// YYYY-MM-DD, inclusive), by day then time. "Own" is the app's: a task OtherOf names someone for (waiting on, assigned
// to or for another person) is left out, so the feed and the views cannot disagree.
func (b *Book) OpenDue(ctx context.Context, from, to string) ([]Due, error) {
	ts, err := b.Query(ctx, Filter{
		Group: []Group{GroupOpen, GroupActive, GroupPaused}, From: from, To: to,
	})
	if err != nil {
		return nil, err
	}
	own := b.Store.Areas.Self
	var out []Due
	for _, t := range ts {
		if t.Due == "" || NeedsConfirm(t) || OtherOf(t, b.Me, own) != "" {
			continue
		}
		out = append(out, Due{ID: t.ID, Title: t.Title, Day: t.Due, Time: t.Time})
	}
	return slices.Clip(out), nil
}
