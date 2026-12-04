package identity

import (
	"errors"
	"testing"

	"kedalio/core/db"
)

// Rolling back is restoring the copy taken before the migration: the 1.2.1 binary (three steps) and the calendar one
// (four) refuse a database that has the fifth, cleanly, and do not run on it with narrowed clients widened.
func TestAnOlderBinaryRefusesADatabaseWithTheScopeColumns(t *testing.T) {
	d := testDB(t)
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{3, 4} {
		if err := db.Migrate(ctx, d, "identity", steps[:n]); !errors.Is(err, db.ErrNewerDatabase) {
			t.Fatalf("the %d-step binary on the five-step database: %v", n, err)
		}
	}
}
