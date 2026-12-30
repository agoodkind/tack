package foundationdb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
)

var (
	errMissingRevision = errors.New("missing audit revision")
	errRevisionDigest  = errors.New("audit revision failed digest verification")
)

// ReadRevision returns the original encoded record and verifies its digest.
//
// Pass the event's organization ID and one of its nonempty record digests.
//
// Example:
//
//	before, err := stores.ReadRevision(ctx, orgID, event.Delta.BeforeSHA256)
//	if err != nil {
//		return err
//	}
//	fmt.Println(string(before))
func (s *Stores) ReadRevision(ctx context.Context, orgID uuid.UUID, digest string) ([]byte, error) {
	prefix := tuple.Tuple{keyAuditRevision, orgID.String(), digest}
	recordRange, err := fdb.PrefixRange(withPrefix(prefix.Pack()))
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.revision.range_failed",
			slog.String("digest", digest),
			slog.Any("err", err),
		)

		return nil, fmt.Errorf("build revision range for %s: %w", digest, err)
	}

	var record []byte
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"read revision "+digest,
		func(transaction fdb.Transaction) error {
			chunks, err := transaction.GetRange(recordRange, fdb.RangeOptions{}).GetSliceWithError()
			if err != nil {
				slog.ErrorContext(
					ctx,
					"audit.revision.read_failed",
					slog.String("digest", digest),
					slog.Any("err", err),
				)

				return fmt.Errorf("read org %s revision %s: %w", orgID, digest, err)
			}

			record = record[:0]

			for _, chunk := range chunks {
				record = append(record, chunk.Value...)
			}

			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	if len(record) == 0 {
		slog.ErrorContext(
			ctx,
			"audit.revision.missing",
			slog.String("digest", digest),
			slog.Any("err", errMissingRevision),
		)

		return nil, fmt.Errorf("org %s digest %s: %w", orgID, digest, errMissingRevision)
	}

	sum := sha256.Sum256(record)
	if hex.EncodeToString(sum[:]) != digest {
		slog.ErrorContext(
			ctx,
			"audit.revision.digest_mismatch",
			slog.String("digest", digest),
			slog.Any("err", errRevisionDigest),
		)

		return nil, fmt.Errorf("org %s digest %s: %w", orgID, digest, errRevisionDigest)
	}

	return record, nil
}
