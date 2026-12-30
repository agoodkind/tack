package foundationdb

import (
	"context"
	"errors"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"

	"goodkind.io/tack/core/telemetry"
)

// versionsPerSecond is FoundationDB's nominal version rate for converting
// lease durations to read versions.
const versionsPerSecond = 1_000_000

// ErrRelayLeaseLost reports an attempt to clear outbox entries without
// owning the relay lease.
var ErrRelayLeaseLost = errors.New("relay does not own the FoundationDB outbox lease")

// relayLeaseRecord stores the relay owner ID and the FoundationDB read
// version at which the lease expires.
type relayLeaseRecord struct {
	Owner          uuid.UUID `json:"owner"`
	ExpiresVersion int64     `json:"expires_version"`
}

// LeasedOpsOutbox checks relay ownership in each transaction that clears
// operator outbox entries.
type LeasedOpsOutbox struct {
	store    *OpsOutboxStore
	owner    uuid.UUID
	versions int64
}

// Leased returns a LeasedOpsOutbox that uses owner and duration to acquire
// and renew the relay lease.
//
// The relay checks ownership before clearing entries.
//
//   - A relay can renew its own lease.
func (s *OpsOutboxStore) Leased(owner uuid.UUID, duration time.Duration) *LeasedOpsOutbox {
	return &LeasedOpsOutbox{
		store:    s,
		owner:    owner,
		versions: int64(duration.Seconds() * versionsPerSecond),
	}
}

func opsOutboxRelayLeaseKey() fdb.Key {
	return fdb.Key(withPrefix(tuple.Tuple{keyOpsOutboxRelayLease}.Pack()))
}

// Hold acquires or renews the caller's lease using the transaction's
// FoundationDB read version.
//
// It returns false when another relay owns an unexpired lease.
//
//   - An active lease can prevent another owner from acquiring it.
func (l *LeasedOpsOutbox) Hold(ctx context.Context) (bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.ops_outbox.relay_lease_hold")(&operationErr)
	held, operationErr := l.hold(ctx)

	return held, operationErr
}

// Release deletes the relay lease only when the caller still owns it.
//
// A different owner prevents deletion.
//
//   - Another owner retains its lease.
func (l *LeasedOpsOutbox) Release(ctx context.Context) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.ops_outbox.relay_lease_release")(&operationErr)
	operationErr = l.release(ctx)

	return operationErr
}

func (l *LeasedOpsOutbox) hold(ctx context.Context) (bool, error) {
	var held bool
	err := transactAuditRead(
		ctx,
		l.store.db,
		func(transaction fdb.Transaction) error {
			held = false
			readVersion, versionErr := transaction.GetReadVersion().Get()
			if versionErr != nil {
				return auditReadStepFailure("read the relay lease version", versionErr)
			}

			lease, found, readErr := readRelayLease(transaction)
			if readErr != nil {
				return readErr
			}

			if found && lease.Owner != l.owner && readVersion < lease.ExpiresVersion {
				return nil
			}

			held = true

			return writeRelayLease(
				transaction,
				relayLeaseRecord{Owner: l.owner, ExpiresVersion: readVersion + l.versions},
			)
		},
	)
	if err != nil {
		return false, auditReadFailure(ctx, "hold the ops outbox relay lease", l.owner, err)
	}

	return held, nil
}

func (l *LeasedOpsOutbox) release(ctx context.Context) error {
	err := transactAuditRead(
		ctx,
		l.store.db,
		func(transaction fdb.Transaction) error {
			lease, found, readErr := readRelayLease(transaction)
			if readErr != nil || !found || lease.Owner != l.owner {
				return readErr
			}

			transaction.Clear(opsOutboxRelayLeaseKey())

			return nil
		},
	)
	if err != nil {
		return auditReadFailure(ctx, "release the ops outbox relay lease", l.owner, err)
	}

	return nil
}
