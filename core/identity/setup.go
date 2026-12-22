package identity

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
)

// The first passkey is made at /setup with a pair code (ADR 0014): `kedalio-core pair -passkey` prints it on the server
// (never a client can), typing it spends it into a waiter only that browser holds, and the registration is accepted
// here. Another one is made only by confirming with an existing passkey (ADR 0013): addStart writes a row already
// approved. A passkey is optional, and there may be more than one.

// errNoPasskeyApproval is every way the approval for a passkey can be of no use.
var errNoPasskeyApproval = errors.New("the approval is not valid: start again on the setup page")

// stepUpBy starts decided_by of an approval a passkey confirmed, followed by that passkey's id.
const stepUpBy = "step-up:"

// addStart is the step-up to add a passkey: only if the assertion of an existing passkey holds, an approved approval of
// purpose passkey is written, in the same transaction, and its waiter returned.
func (i *Identity) addStart(ctx context.Context, sid, nonce string, assertion Assertion) (waiter string, err error) {
	waiter = randomToken(32)
	act := StepUp{Action: ActionAddPasskey, Session: sid, Nonce: nonce}
	err = i.Passkeys.ApplyStepUp(ctx, act, assertion, func(tx *sql.Tx) error {
		now := i.Auth.now()
		// no code leads to this row: its hash is of a value nobody is given
		_, err := tx.ExecContext(ctx,
			`insert into approvals (hash, waiter, purpose, created, expires, state, decided_by, decided)
			 values (?, ?, ?, ?, ?, 'approved', ?, ?)`,
			hash(randomToken(32)), hash(waiter), PurposePasskey, now.UnixMilli(), now.Add(challengeTTL).UnixMilli(),
			stepUpBy+assertion.Credential, now.UnixMilli())
		return err
	})
	return waiter, err
}

// passkeyAccept keeps a passkey the owner approved. The registration is checked before the approval is spent, so a bad
// one does not cost the owner the approval. Spending it, deciding whether it still counts and keeping the key are one
// transaction, so two registrations cannot both win: a pair code makes only the first passkey, and an approval confirmed
// by a passkey holds only while that passkey is there.
func (i *Identity) passkeyAccept(ctx context.Context, waiter string, reg Registration, label string) error {
	cred, err := i.Passkeys.Check(ctx, reg)
	if err != nil {
		return err
	}
	tx, err := i.Auth.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var by string
	err = tx.QueryRowContext(ctx,
		`update approvals set state = 'done' where waiter = ? and expires > ?
		   and (purpose = ? and state = ? or purpose = ? and state = 'approved' and decided_by like ?)
		 returning coalesce(decided_by, '')`,
		hash(waiter), i.Auth.now().UnixMilli(), PurposePairPasskey, pairWaiting, PurposePasskey, stepUpBy+"%").Scan(&by)
	if errors.Is(err, sql.ErrNoRows) {
		return errNoPasskeyApproval
	}
	if err != nil {
		return err
	}
	if id, ok := strings.CutPrefix(by, stepUpBy); ok {
		var there bool
		if err := tx.QueryRowContext(ctx, "select exists(select 1 from passkeys where id = ?)", id).Scan(&there); err != nil {
			return err
		}
		if !there {
			return errNoPasskeyApproval
		}
	} else if has, err := hasPasskey(ctx, tx); err != nil {
		return err
	} else if has {
		return ErrPasskeyOnly
	}
	if err := i.Passkeys.add(ctx, tx, cred, label); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// the owner's record that one was made, since a relayed code could have made one they did not mean to (no secret in it)
	slog.Info("identity: passkey added", "id", truncate(cred.ID, 8), "name", cleanLine(label, 60))
	return nil
}
