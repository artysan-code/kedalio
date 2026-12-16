package memory

import "testing"

// the previous release must still start on a database the new code opened: the memory schema keeps its number, and the
// moves table is a step of its own name
func TestMovesAreAMigrationOfTheirOwn(t *testing.T) {
	st, _ := memStore(t)
	var mem, moves int
	if err := st.db.QueryRowContext(ctx, "select version from schema_versions where name = 'memory'").Scan(&mem); err != nil {
		t.Fatal(err)
	}
	if err := st.db.QueryRowContext(ctx, "select version from schema_versions where name = 'memory_moves'").Scan(&moves); err != nil {
		t.Fatal(err)
	}
	if mem != len(Migrations) || moves != len(moveMigrations) {
		t.Errorf("memory %d (steps %d), memory_moves %d", mem, len(Migrations), moves)
	}
	if err := Migrate(ctx, st.db); err != nil {
		t.Errorf("a second Migrate: %v", err)
	}
}
