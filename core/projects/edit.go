package projects

import (
	"context"
	"database/sql"
	"strings"
)

// Unignore forgets «no project» for a folder: it is a project's place now.
func (s *Store) Unignore(ctx context.Context, dir string) error {
	_, err := s.DB.ExecContext(ctx, "delete from folder_ignores where dir = ?", SameDir(dir))
	return err
}

// exactPlaces are the places a dir and a repository name: the folder is the place itself, not a folder under it (a
// session in a subfolder is held by the place, but the place is what a move or a detach takes).
func (s *Store) exactPlaces(ctx context.Context, dir, repo string) ([]Place, error) {
	if dir == "" && repo == "" {
		return nil, &RefusedError{"give dir, repo or both"}
	}
	all, err := s.Places(ctx)
	if err != nil {
		return nil, err
	}
	var out []Place
	for _, p := range all {
		switch {
		case dir != "" && p.Kind == KindFolder && SameDir(p.Value) == SameDir(dir):
			out = append(out, p)
		case repo != "" && p.Kind == KindRepo && SameRemote(p.Value) == SameRemote(repo):
			out = append(out, p)
		}
	}
	for _, want := range []struct{ given, kind string }{{dir, KindFolder}, {repo, KindRepo}} {
		if want.given == "" {
			continue
		}
		found := false
		for _, p := range out {
			found = found || p.Kind == want.kind
		}
		if !found {
			return nil, &RefusedError{want.given + " is not a place of any project (a " + want.kind + " place is the exact one)"}
		}
	}
	return out, nil
}

// MovePlaces gives the exact places dir and repo name to project `to`, and forgets the folder's «not a project». It
// answers the project they were in; places of two projects in one call are refused, so «from» is one answer.
func (s *Store) MovePlaces(ctx context.Context, dir, repo, to string) (string, []Place, error) {
	ps, err := s.exactPlaces(ctx, dir, repo)
	if err != nil {
		return "", nil, err
	}
	from := ps[0].Path
	for _, p := range ps {
		if p.Path != from {
			return "", nil, &RefusedError{"the folder is a place of " + from + " and the repository of " + p.Path + ": move them one at a time"}
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	for _, p := range ps {
		if _, err := tx.ExecContext(ctx, "update project_places set path = ? where kind = ? and value = ?", to, p.Kind, p.Value); err != nil {
			return "", nil, err
		}
		if p.Kind == KindFolder {
			if _, err := tx.ExecContext(ctx, "delete from folder_ignores where dir = ?", SameDir(p.Value)); err != nil {
				return "", nil, err
			}
		}
	}
	return from, ps, tx.Commit()
}

// Detach deletes the exact places dir and repo name and answers them with the project each was in.
func (s *Store) Detach(ctx context.Context, dir, repo string) ([]Place, error) {
	ps, err := s.exactPlaces(ctx, dir, repo)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, p := range ps {
		if _, err := tx.ExecContext(ctx, "delete from project_places where kind = ? and value = ?", p.Kind, p.Value); err != nil {
			return nil, err
		}
	}
	return ps, tx.Commit()
}

// CheckRename says what a rename of `from` to `to` would move (places and settings of that exact path), or refuses
// with what the two have in common: it runs before anything is changed.
func (s *Store) CheckRename(ctx context.Context, from, to string) (places, settings int, err error) {
	if from == to {
		return 0, 0, &RefusedError{"from and to are the same path"}
	}
	var fromRepos, toRepos int
	if err := s.DB.QueryRowContext(ctx, "select count(*) from project_places where path = ?", from).Scan(&places); err != nil {
		return 0, 0, err
	}
	if err := s.DB.QueryRowContext(ctx, "select count(*) from project_places where path = ? and kind = 'repo'", from).Scan(&fromRepos); err != nil {
		return 0, 0, err
	}
	if err := s.DB.QueryRowContext(ctx, "select count(*) from project_places where path = ? and kind = 'repo'", to).Scan(&toRepos); err != nil {
		return 0, 0, err
	}
	if fromRepos > 0 && toRepos > 0 {
		return 0, 0, &RefusedError{from + " and " + to + " both have a repository: detach one first"}
	}
	if err := s.DB.QueryRowContext(ctx, "select count(*) from project_settings where path = ?", from).Scan(&settings); err != nil {
		return 0, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, "select name from project_settings where path = ? and name in (select name from project_settings where path = ?) order by name", to, from)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var both []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return 0, 0, err
		}
		both = append(both, n)
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	if len(both) > 0 {
		return 0, 0, &RefusedError{from + " and " + to + " both have the setting " + strings.Join(both, ", ") + ": clear one with settings_set first"}
	}
	return places, settings, nil
}

// Rename moves the places and the settings of the exact path `from` to `to` in one transaction, and forgets the
// «not a project» of the folders it moved. Run again after it, it moves nothing and says so.
func (s *Store) Rename(ctx context.Context, from, to string) (places, settings int, err error) {
	if _, _, err := s.CheckRename(ctx, from, to); err != nil {
		return 0, 0, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "delete from folder_ignores where dir in (select value from project_places where kind = 'folder' and path = ?)", from); err != nil {
		return 0, 0, err
	}
	count := func(r sql.Result, err error) (int, error) {
		if err != nil {
			return 0, err
		}
		n, err := r.RowsAffected()
		return int(n), err
	}
	if places, err = count(tx.ExecContext(ctx, "update project_places set path = ? where path = ?", to, from)); err != nil {
		return 0, 0, err
	}
	if settings, err = count(tx.ExecContext(ctx, "update project_settings set path = ? where path = ?", to, from)); err != nil {
		return 0, 0, err
	}
	return places, settings, tx.Commit()
}

// PlaceOf is the project that has exactly this folder as a place, "" when none does; a folder only held by a place is
// not one.
func (s *Store) PlaceOf(ctx context.Context, dir string) (string, error) {
	ps, err := s.Places(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range ps {
		if p.Kind == KindFolder && SameDir(p.Value) == SameDir(dir) {
			return p.Path, nil
		}
	}
	return "", nil
}
