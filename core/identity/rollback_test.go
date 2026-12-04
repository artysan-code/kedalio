package identity

import (
	"errors"
	"testing"

	"kedalio/core/db"
)

// Rolling back is restoring the copy taken before the migration: the 1.2.1 binary (three steps) refuses a database that
// has the fourth, cleanly, and does not run on it with narrowed clients widened.
func TestAnOlderBinaryRefusesADatabaseWithTheScopeColumns(t *testing.T) {
	d := testDB(t)
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, d, "identity", steps[:3]); !errors.Is(err, db.ErrNewerDatabase) {
		t.Fatalf("the three-step binary on the four-step database: %v", err)
	}
}
