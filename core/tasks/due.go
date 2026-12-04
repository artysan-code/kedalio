package tasks

import (
	"context"
	"database/sql"
	"strings"
)

// Due is an open task that has a due day, as much of it as the calendar feed may tell.
type Due struct {
	ID, Title, Day, Time string
}

// OpenDue is the open tasks (todo, doing, waiting) of the account `me` with a due day from `from` to `to` (both
// YYYY-MM-DD, inclusive), by day then time. A task with no `for` is for the account, as in Query.
func OpenDue(ctx context.Context, sqldb *sql.DB, me, from, to string) ([]Due, error) {
	rows, err := sqldb.QueryContext(ctx,
		`select id, title, due, coalesce(time, '') from task_index
		 where grp <> ? and due is not null and due >= ? and due <= ? and coalesce(for_, ?) = ?
		 order by due, coalesce(time, '99'), id`,
		string(GroupClosed), from, to, strings.ToLower(me), strings.ToLower(me))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Due
	for rows.Next() {
		var d Due
		if err := rows.Scan(&d.ID, &d.Title, &d.Day, &d.Time); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
