package memory

import (
	"context"
	"database/sql"

	"kedalio/core/db"
)

// asofSteps is the table that says the past was changed: one row, bumped in the transaction of a redaction or of a stamp,
// so that every process sees it. It has its own migration name (not a step of the memory's), so the release before still
// starts on a database that has it.
var asofSteps = []string{`create table if not exists asof_epoch (id integer primary key check (id = 1), n integer not null);
insert or ignore into asof_epoch (id, n) values (1, 0);`}

func migrateAsOf(ctx context.Context, d *sql.DB) error { return db.Migrate(ctx, d, "asof", asofSteps) }

func bumpEpoch(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "update asof_epoch set n = n + 1 where id = 1")
	return err
}
