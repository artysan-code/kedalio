package memory

import (
	"testing"

	"kedalio/core/db"
	"kedalio/core/memory/search"
)

func TestAnOlderDatabaseGetsTheEpochTableAndAChangeOfThePastBumpsIt(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	// as a release before made it: the memory's own steps and the moves, no asof table
	if err := db.Migrate(ctx, d, "memory", Migrations); err != nil {
		t.Fatal(err)
	}
	if err := migrateMoves(ctx, d); err != nil {
		t.Fatal(err)
	}
	ix, err := search.New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	s := New(d, ix)
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	write(t, s, "notes/a.md", pageOf("A", "password SEKRIT"))
	epoch := func(want int) {
		t.Helper()
		var n int
		if err := d.QueryRowContext(ctx, "select n from asof_epoch where id = 1").Scan(&n); err != nil || n != want {
			t.Errorf("epoch %d, want %d: %v", n, want, err)
		}
	}
	epoch(0)
	if err := s.SetStamps(ctx, "notes/a.md", "", "2026-03-01T10:00:00Z", ""); err != nil {
		t.Fatal(err)
	}
	epoch(1)
	if _, err := s.Redact(ctx, "notes/a.md", 0, fakeRedact, false); err != nil {
		t.Fatal(err)
	}
	epoch(2)
}
