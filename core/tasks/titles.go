package tasks

import (
	"context"
	"strings"
)

// Titled is an open task as far as the index has it: enough to name it, without reading its page.
type Titled struct {
	ID, Title, Project, Parent, Due, Time string
	// Unconfirmed is a task a cloud client made, which waits for the owner (ToConfirm), or whose words are its own.
	Unconfirmed bool
}

// OpenTitles is the open tasks from the index alone, the last changed first. It is asked at every recall and at every
// task saved, over a book of thousands: reading each page took longer than the recall itself.
func (b *Book) OpenTitles(ctx context.Context) ([]Titled, error) {
	rows, err := b.DB.QueryContext(ctx, `select id, title, coalesce(project, ''), coalesce(parent, ''), coalesce(due, ''), coalesce(time, ''),
		coalesce(labels, '') from task_index where grp <> ? order by updated desc, id`, string(GroupOf(Done)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Titled
	for rows.Next() {
		var t Titled
		var labels string
		if err := rows.Scan(&t.ID, &t.Title, &t.Project, &t.Parent, &t.Due, &t.Time, &labels); err != nil {
			return nil, err
		}
		// a row written by 1.15.0 may hold the old mark: read as its page is (Unmarked)
		t.Unconfirmed = !Marked(t.Title) && (strings.Contains(labels, ","+ToConfirm+",") || strings.Contains(labels, ","+WebWords+","))
		t.Title = StripMarks(t.Title)
		out = append(out, t)
	}
	return out, rows.Err()
}

// ProjectNames is every project a task has or had, from the index.
func (b *Book) ProjectNames(ctx context.Context) ([]string, error) {
	rows, err := b.DB.QueryContext(ctx, "select distinct project from task_index where project <> '' order by project")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
