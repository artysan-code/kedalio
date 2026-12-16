// Package features is the one place for the core's optional features: each is a named switch, off until the owner turns
// it on, so that nobody who upgrades finds anything turned on by itself. What a switch hides (a tool, an argument, a
// sentence of the instructions) is decided by the mcp package from the Set read here.
//
// The switches live in the encrypted database under their own migration name, so the release before still starts on a
// database this one has opened.
package features

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"kedalio/core/db"
)

// Feature is one switch. Line is the one-line explanation shown to the owner beside it; Instruction, when not empty, is
// a sentence added to the instructions the server sends on connecting, only while the feature is on.
type Feature struct {
	Name, Line  string
	Instruction string
	// Cloud: a cloud client (claude.ai, ChatGPT, a phone), or one signed in at a smaller scope, is told the Instruction too. Only for a feature that is about how
	// any assistant behaves and names no tool such a client lacks.
	Cloud bool
}

// steps are appended to and never edited.
var steps = []string{
	`create table features (name text primary key, on_ integer not null);`,
}

// Migrate brings the table of switches up to date.
func Migrate(ctx context.Context, d *sql.DB) error { return db.Migrate(ctx, d, "features", steps) }

// Set is the features that are on: the sorted names, comma separated. It is comparable, so it can key a map.
type Set string

// Has says whether the named feature is on. A nil-safe zero Set has none on.
func (s Set) Has(name string) bool {
	if s == "" || name == "" {
		return false
	}
	return slices.Contains(strings.Split(string(s), ","), name)
}

// refresh is how long a read of the table is reused; a change made in this process is seen at once.
const refresh = time.Second

// Store reads and writes the switches of one database. Several processes may share the database, each with its own Store.
type Store struct {
	DB *sql.DB
	// Registry is the features there are; the package's Registry when nil. Tests inject their own.
	Registry []Feature

	mu   sync.Mutex
	set  Set
	read time.Time
	ok   bool
}

// New migrates the table and makes the store.
func New(ctx context.Context, d *sql.DB) (*Store, error) {
	if err := Migrate(ctx, d); err != nil {
		return nil, err
	}
	return &Store{DB: d}, nil
}

// Features is the registry the store answers for.
func (s *Store) Features() []Feature {
	if s.Registry != nil {
		return s.Registry
	}
	return Registry
}

func (s *Store) known(name string) (Feature, bool) {
	for _, f := range s.Features() {
		if f.Name == name {
			return f, true
		}
	}
	return Feature{}, false
}

// Enabled is the set of registered features that are on. A feature absent from the table is off, and so is a name in the
// table that is no longer registered. The read is reused for a second.
func (s *Store) Enabled(ctx context.Context) (Set, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ok && time.Since(s.read) < refresh {
		return s.set, nil
	}
	rows, err := s.DB.QueryContext(ctx, "select name from features where on_ = 1")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var on []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return "", err
		}
		if _, ok := s.known(n); ok {
			on = append(on, n)
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	slices.Sort(on)
	s.set, s.read, s.ok = Set(strings.Join(on, ",")), time.Now(), true
	return s.set, nil
}

// SetOn turns a registered feature on or off; an unknown name is refused.
func (s *Store) SetOn(ctx context.Context, name string, on bool) error {
	return s.SetMany(ctx, map[string]bool{name: on})
}

// SetMany changes several switches in one transaction: all of them or none.
func (s *Store) SetMany(ctx context.Context, changes map[string]bool) error {
	for n := range changes {
		if _, ok := s.known(n); !ok {
			return fmt.Errorf("no feature %q", n)
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for n, on := range changes {
		v := 0
		if on {
			v = 1
		}
		if _, err := tx.ExecContext(ctx, "insert into features (name, on_) values (?, ?) on conflict (name) do update set on_ = excluded.on_", n, v); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.mu.Lock()
	s.ok = false
	s.mu.Unlock()
	return nil
}
