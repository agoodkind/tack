package foundationdb

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
)

// auditReadTransactionTimeout limits one read lifecycle transaction.
const auditReadTransactionTimeout = 5 * time.Second

// AuditReadStore implements [audit.ReadLifecycle] for product reads.
type AuditReadStore struct {
	db    fdb.Database
	clock clock.Clock
}

// AuditReads returns the read lifecycle store on the shared FoundationDB
// connection.
//
// The injected clock supplies admission, lease, and retention times.
//
//   - The store records a pending read before finalization.
func (s *Stores) AuditReads(source clock.Clock) *AuditReadStore {
	return &AuditReadStore{db: s.db, clock: source}
}

var _ audit.ReadLifecycle = (*AuditReadStore)(nil)

// auditReadPending stores an admitted read until finalization or recovery
// saves a terminal event.
type auditReadPending struct {
	Owner             uuid.UUID       `json:"owner"`
	Generation        uint64          `json:"generation"`
	AdmissionDeadline time.Time       `json:"admission_deadline"`
	LeaseDeadline     time.Time       `json:"lease_deadline"`
	Template          json.RawMessage `json:"template"`
}

func auditReadPendingKey(eventID uuid.UUID) fdb.Key {
	return fdb.Key(withPrefix(tuple.Tuple{keyAuditReadPending, eventID.String()}.Pack()))
}

func auditReadExpiryKey(bucket uint16, deadline time.Time, eventID uuid.UUID) fdb.Key {
	return fdb.Key(
		withPrefix(
			tuple.Tuple{
				keyAuditReadExpiry,
				int64(bucket),
				deadline.UnixNano(),
				eventID.String(),
			}.Pack(),
		),
	)
}

// auditReadDueRange returns the range of expiry or cleanup keys for bucket
// with times at or before limit.
func auditReadDueRange(family string, bucket uint16, limit time.Time) fdb.KeyRange {
	begin := withPrefix(tuple.Tuple{family, int64(bucket)}.Pack())
	end := withPrefix(tuple.Tuple{family, int64(bucket), limit.UnixNano() + 1}.Pack())

	return fdb.KeyRange{Begin: fdb.Key(begin), End: fdb.Key(end)}
}

// BeginRead saves pending state with generation one, an admission deadline,
// and a lease before the caller reads data.
//
// A retry by the same owner with the same template at or before the
// admission deadline returns the saved token.
//
//   - The first lease starts at generation 1.
func (s *AuditReadStore) BeginRead(
	ctx context.Context,
	admission audit.ReadAdmission,
) (audit.ReadToken, error) {
	eventID := admission.Token.EventID
	if err := audit.ValidateReadAdmission(admission); err != nil {
		return audit.ReadToken{}, auditReadFailure(ctx, "begin audit read", eventID, err)
	}

	template, err := json.Marshal(admission.Template)
	if err != nil {
		return audit.ReadToken{}, auditReadFailure(ctx, "encode audit read template", eventID, err)
	}

	var token audit.ReadToken
	err = transactAuditRead(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			now := s.clock.Now()
			pending, found, err := readAuditRecord[auditReadPending](
				transaction,
				auditReadPendingKey(eventID),
			)
			if err != nil {
				return err
			}

			if found {
				token, err = retriedAdmission(pending, admission.Token.Owner, template, now)
				token.EventID = eventID

				return err
			}

			_, finished, err := readAuditRecord[auditReadReceipt](
				transaction,
				auditReadReceiptKey(eventID),
			)
			if err != nil {
				return err
			}

			if finished {
				return audit.ErrReadOwnerLost
			}

			pending = auditReadPending{
				Owner:             admission.Token.Owner,
				Generation:        audit.ReadFirstGeneration,
				AdmissionDeadline: now.Add(audit.ReadAdmissionRetryWindow),
				LeaseDeadline:     now.Add(audit.ReadLease),
				Template:          template,
			}
			token = audit.ReadToken{
				EventID:           eventID,
				Owner:             pending.Owner,
				Generation:        pending.Generation,
				AdmissionDeadline: pending.AdmissionDeadline,
			}

			return writePending(transaction, eventID, pending)
		},
	)
	if err != nil {
		return audit.ReadToken{}, auditReadFailure(ctx, "begin audit read", eventID, err)
	}

	return token, nil
}

// retriedAdmission returns the saved token for a retry by the same owner
// with the same template at or before the admission deadline.
func retriedAdmission(
	pending auditReadPending,
	owner uuid.UUID,
	template []byte,
	now time.Time,
) (audit.ReadToken, error) {
	if pending.Owner != owner || !bytes.Equal(pending.Template, template) {
		return audit.ReadToken{}, audit.ErrReadOwnerLost
	}

	if now.After(pending.AdmissionDeadline) {
		return audit.ReadToken{}, audit.ErrReadAdmissionExpired
	}

	return audit.ReadToken{
		EventID:           uuid.Nil,
		Owner:             pending.Owner,
		Generation:        pending.Generation,
		AdmissionDeadline: pending.AdmissionDeadline,
	}, nil
}
