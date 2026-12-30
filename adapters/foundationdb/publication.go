package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

// AcknowledgePublished marks matching receipts as published and schedules
// their cleanup in one transaction.
//
// The receipt digest must match the published event.
//
//   - A matching receipt gains a publication time.
func (s *AuditReadStore) AcknowledgePublished(
	ctx context.Context,
	reads []audit.PublishedRead,
) error {
	err := transactAuditRead(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			return acknowledgeReads(tr, s.clock.Now(), reads)
		},
	)
	if err != nil {
		return auditReadFailure(ctx, "acknowledge audit reads", uuid.Nil, err)
	}

	return nil
}

// acknowledgeReads skips reads without receipts. It returns an error when
// the acknowledgment digest differs from the receipt digest, even after
// publication. It does not change a published receipt when the digest
// matches. For an unpublished receipt with a matching digest, it records now
// as the publication time and schedules cleanup within tr.
func acknowledgeReads(
	transaction fdb.Transaction,
	now time.Time,
	reads []audit.PublishedRead,
) error {
	for _, read := range reads {
		key := auditReadReceiptKey(read.EventID)
		receipt, found, err := readAuditRecord[auditReadReceipt](transaction, key)
		if err != nil {
			return err
		}

		if !found {
			continue
		}

		if receipt.Digest != read.Digest {
			wrapped := fmt.Errorf(
				"acknowledge audit read %s: %w",
				read.EventID,
				errDigestDiffersFromTheReceiptDigest,
			)
			slog.Error("foundationdb.acknowledge_reads_failed", slog.Any("err", wrapped))

			return wrapped
		}

		if !receipt.PublishedAt.IsZero() {
			continue
		}

		receipt.PublishedAt = now
		if err := writeAuditRecord(transaction, key, receipt); err != nil {
			return err
		}

		transaction.Set(auditReadCleanupKey(audit.ReadBucket(read.EventID), now, read.EventID), nil)
	}

	return nil
}

// readAuditRecord decodes the JSON record at key and returns false when the
// key does not exist.
func readAuditRecord[Record auditRecord](tr fdb.Transaction, key fdb.Key) (Record, bool, error) {
	var record Record
	encoded, err := tr.Get(key).Get()
	if err != nil {
		return record, false, auditReadStepFailure("read audit read record", err)
	}

	if len(encoded) == 0 {
		return record, false, nil
	}

	if err := json.Unmarshal(encoded, &record); err != nil {
		return record, false, auditReadStepFailure("decode audit read record", err)
	}

	return record, true, nil
}

// writeAuditRecord encodes record as JSON at key.
func writeAuditRecord[Record auditRecord](
	transaction fdb.Transaction,
	key fdb.Key,
	record Record,
) error {
	encoded, err := json.Marshal(record)
	if err != nil {
		return auditReadStepFailure("encode audit read record", err)
	}

	transaction.Set(key, encoded)

	return nil
}
