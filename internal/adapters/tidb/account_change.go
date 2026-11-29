package tidb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/domain"
)

const (
	transactionAttempts  = 5
	mysqlDuplicateKey    = 1062
	mysqlLockWaitTimeout = 1205
	mysqlDeadlock        = 1213
	tidbWriteConflict    = 9007
)

type scanner interface {
	Scan(...any) error
}

func accountOperation(ctx context.Context, verb audit.Verb, orgID uuid.UUID) (audit.Event, error) {
	operation, err := audit.RequireMutationContext(ctx)
	if err != nil {
		return audit.Event{}, fmt.Errorf("record %s in org %s: %w", verb, orgID, err)
	}

	operation.Verb = string(verb)
	operation.Context.OrgID = orgID
	return operation, nil
}

func queueAccountChange[Record any](
	ctx context.Context,
	tx *sql.Tx,
	operation audit.Event,
	target audit.Target,
	before, after *Record,
) error {
	beforeJSON, err := encodeAccountRevision(before)
	if err != nil {
		return fmt.Errorf("encode account revision before %s: %w", target.ID, err)
	}

	afterJSON, err := encodeAccountRevision(after)
	if err != nil {
		return fmt.Errorf("encode account revision after %s: %w", target.ID, err)
	}

	change := audit.Change{
		EventID: uuid.Must(uuid.NewV7()),
		Target:  target,
		Before:  beforeJSON,
		After:   afterJSON,
		Changed: nil,
	}
	event, err := audit.RevisionEvent(operation, change, clock.Now().UTC())
	if err != nil {
		return fmt.Errorf("build account revision %s: %w", change.EventID, err)
	}

	event.Verb = operation.Verb
	return audit.QueueTiDBEvent(ctx, tx, event)
}

func encodeAccountRevision[Record any](record *Record) (json.RawMessage, error) {
	if record == nil {
		return nil, nil
	}
	return json.Marshal(record)
}

func changeTransaction(ctx context.Context, db *sql.DB, work func(*sql.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := accountTransaction(ctx, db, work)
		if err == nil {
			return nil
		}

		if !retryableTransactionError(err) || attempt == transactionAttempts {
			return fmt.Errorf("TiDB account transaction attempt %d: %w", attempt, accountDatabaseError(err))
		}

		timer := time.NewTimer(time.Duration(attempt) * 10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.Join(err, ctx.Err())
		case <-timer.C:
		}
	}
}

func accountTransaction(ctx context.Context, db *sql.DB, work func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: false})
	if err != nil {
		return fmt.Errorf("begin TiDB account transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := work(tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit TiDB account transaction: %w", err)
	}

	return nil
}

func retryableTransactionError(err error) bool {
	var databaseError *mysql.MySQLError
	if !errors.As(err, &databaseError) {
		return false
	}

	return databaseError.Number == mysqlDeadlock ||
		databaseError.Number == mysqlLockWaitTimeout ||
		databaseError.Number == tidbWriteConflict
}

func accountDatabaseError(err error) error {
	var databaseError *mysql.MySQLError
	if errors.As(err, &databaseError) && databaseError.Number == mysqlDuplicateKey {
		return domain.ErrAlreadyExists
	}
	return err
}
