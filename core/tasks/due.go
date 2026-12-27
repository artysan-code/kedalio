package tasks

import (
	"context"
	"slices"
	"strings"
)

// fromTheWeb follows a title of the web in the calendar feed, which people read: the mark has no room there.
const fromTheWeb = " (from the web)"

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
		title := t.Title
		if HasWebWords(t) {
			title = StripMarks(title) + fromTheWeb
		}
		out = append(out, Due{ID: t.ID, Title: title, Day: t.Due, Time: t.Time})
	}
	return slices.Clip(out), nil
}

func nameOf(t string) string { return mdSuffix.ReplaceAllString(lastPart(t), "") }

// isOwner reports whether a person reference is the owner: the account itself, or a page of the owner's own area
// (`io/`, `me/`).
func isOwner(who, me, own string) bool {
	return strings.EqualFold(who, me) || strings.HasPrefix(strings.TrimSuffix(strings.TrimPrefix(who, "[["), "]]"), own+"/")
}

// OtherOf is who a task waits on or belongs to when it is not the owner's to move (waiting on someone, assigned to
// someone else, or for someone), else "". own is the owner's area.
func OtherOf(t Task, me, own string) string {
	for _, r := range []*Rel{WaitingOnOf(t), AssignedOf(t), ForOf(t)} {
		if r != nil && r.Target != "" && !isOwner(r.Target, me, own) {
			return nameOf(r.Target)
		}
	}
	return ""
}
