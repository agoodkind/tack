package tidb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/org"
	auditadapter "goodkind.io/tack/internal/audit"
)

const (
	transactionAttempts      = 5
	transactionRetryInterval = 10 * time.Millisecond
	mysqlDuplicateKey        = 1062
	mysqlLockWaitTimeout     = 1205
	mysqlDeadlock            = 1213
	tidbWriteConflict        = 9007
)

type accountRevision interface {
	userRevision | tokenRevision | org.Member
}

func accountOperation(ctx context.Context, verb audit.Verb, orgID uuid.UUID) (audit.Event, error) {
	operation, err := audit.RequireMutationContext(ctx)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.account_audit_context_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return audit.Event{}, fmt.Errorf("record %s in org %s: %w", verb, orgID, err)
	}

	operation.Verb = string(verb)
	operation.Context.OrgID = orgID

	return operation, nil
}

func queueAccountChange[Record accountRevision](
	ctx context.Context,
	transaction *sql.Tx,
	operation audit.Event,
	target audit.Target,
	before *Record,
	after *Record,
) error {
	beforeJSON, err := encodeAccountRevision(before)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.account_revision_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return fmt.Errorf("encode account revision before %s: %w", target.ID, err)
	}

	afterJSON, err := encodeAccountRevision(after)
	if err != nil {
		return fmt.Errorf("encode account revision after %s: %w", target.ID, err)
	}

	change := audit.Change{
		EventID:   uuid.Must(uuid.NewV7()),
		Target:    target,
		Before:    beforeJSON,
		After:     afterJSON,
		Changed:   nil,
		Protected: nil,
	}
	event, err := audit.RevisionEvent(operation, change, clock.Now().UTC())
	if err != nil {
		return fmt.Errorf("build account revision %s: %w", change.EventID, err)
	}

	event.Verb = operation.Verb
	if err := auditadapter.QueueTiDBEvent(ctx, transaction, event); err != nil {
		return fmt.Errorf("queue TiDB account revision %s: %w", event.EventID, err)
	}

	return nil
}

func encodeAccountRevision[Record accountRevision](record *Record) (json.RawMessage, error) {
	if record == nil {
		return nil, nil
	}

	encoded, err := json.Marshal(record)
	if err != nil {
		slog.Error(
			"tidb.account_revision_encode_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return nil, fmt.Errorf("marshal TiDB account revision: %w", err)
	}

	return encoded, nil
}

func changeTransaction(ctx context.Context, db *sql.DB, work func(*sql.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := accountTransaction(ctx, db, work)
		if err == nil {
			return nil
		}

		if !retryableTransactionError(err) || attempt == transactionAttempts {
			slog.ErrorContext(
				ctx,
				"tidb.account_transaction_failed",
				slog.Int("attempt", attempt),
				slog.String("err", databaseErrorKind(err)),
			)

			return fmt.Errorf(
				"TiDB account transaction attempt %d: %w",
				attempt,
				accountDatabaseError(err),
			)
		}

		timer := time.NewTimer(time.Duration(attempt) * transactionRetryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()

			return errors.Join(err, ctx.Err())
		case <-timer.C:
		}
	}
}

func accountTransaction(ctx context.Context, db *sql.DB, work func(*sql.Tx) error) error {
	transaction, err := db.BeginTx(
		ctx,
		&sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: false},
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.account_transaction_begin_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return fmt.Errorf("begin TiDB account transaction: %w", err)
	}

	defer func() { _ = transaction.Rollback() }()

	if err := work(transaction); err != nil {
		return err
	}

	if err := transaction.Commit(); err != nil {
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
