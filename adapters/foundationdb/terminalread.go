package foundationdb

import (
	"context"
	"encoding/json"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

// auditReadReceipt stores the terminal record of one read. PublishedAt
// remains zero until the relay acknowledges publication.
type auditReadReceipt struct {
	Owner       uuid.UUID     `json:"owner"`
	Generation  uint64        `json:"generation"`
	Digest      string        `json:"digest"`
	Outcome     audit.Outcome `json:"outcome"`
	PublishedAt time.Time     `json:"published_at,omitzero"`
}

// auditRecord restricts read lifecycle JSON records to pending reads and
// terminal receipts.
type auditRecord interface {
	auditReadPending | auditReadReceipt
}

func auditReadReceiptKey(eventID uuid.UUID) fdb.Key {
	return fdb.Key(withPrefix(tuple.Tuple{keyAuditReadReceipt, eventID.String()}.Pack()))
}

func auditReadCleanupKey(bucket uint16, published time.Time, eventID uuid.UUID) fdb.Key {
	return fdb.Key(
		withPrefix(
			tuple.Tuple{
				keyAuditReadCleanup,
				int64(bucket),
				published.UnixNano(),
				eventID.String(),
			}.Pack(),
		),
	)
}

// FinalizeRead saves the final event in the outbox, saves its digest in a
// terminal receipt, and removes pending state in one transaction.
//
// If pending state does not exist, a receipt from the same owner with the
// same digest confirms an earlier commit. Finalization never recreates
// missing pending state.
//
//   - A repeated finalization compares the saved digest.
func (s *AuditReadStore) FinalizeRead(ctx context.Context, completion audit.ReadCompletion) error {
	token := completion.Token
	err := transactAuditRead(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			pending, found, err := readAuditRecord[auditReadPending](
				transaction,
				auditReadPendingKey(token.EventID),
			)
			if err != nil {
				return err
			}

			if !found {
				return confirmFinalized(transaction, completion)
			}

			if pending.Owner != token.Owner || pending.Generation != token.Generation {
				return audit.ErrReadOwnerLost
			}

			var template audit.Event
			if err := json.Unmarshal(pending.Template, &template); err != nil {
				return auditReadStepFailure("decode the pending template", err)
			}

			encoded, err := audit.CheckReadCompletion(template, completion)
			if err != nil {
				return auditReadStepFailure("check the final event", err)
			}

			if err := NewOutboxWriter(transaction).WriteEncodedEvent(ctx, encoded); err != nil {
				return err
			}

			clearPending(transaction, token.EventID, pending)

			return writeAuditRecord(
				transaction,
				auditReadReceiptKey(token.EventID),
				auditReadReceipt{
					PublishedAt: time.Time{},
					Owner:       token.Owner,
					Generation:  token.Generation,
					Digest:      encoded.TransportDigest,
					Outcome:     completion.Event.Outcome,
				},
			)
		},
	)
	if err != nil {
		return auditReadFailure(ctx, "finalize audit read", token.EventID, err)
	}

	return nil
}

// confirmFinalized accepts a retry only when the receipt matches the owner
// and digest and records a terminal outcome other than incomplete.
func confirmFinalized(tr fdb.Transaction, completion audit.ReadCompletion) error {
	receipt, found, err := readAuditRecord[auditReadReceipt](
		tr,
		auditReadReceiptKey(completion.Token.EventID),
	)
	if err != nil {
		return err
	}

	if !found ||
		!audit.ConfirmsReadCommit(receipt.Owner, receipt.Digest, receipt.Outcome, completion) {
		return audit.ErrReadOwnerLost
	}

	return nil
}
