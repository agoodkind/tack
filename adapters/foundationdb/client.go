package foundationdb

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
)

const apiVersion = 740

// Open opens a connection to FoundationDB using the given cluster file. API
// version is pinned to 740 (FDB 7.4.x). Call once at process startup; the
// returned DB is safe for concurrent use.
//
// transactionTimeout bounds every transaction this database creates,
// retries included: at API version 740 the binding does not reset the
// option after a retryable error, so one value bounds the whole retry loop.
// A zero or negative value sets no option (TACK-408). The timeout is a
// property of the returned database, shared by every transaction it
// creates.
//
//   - A zero timeout leaves the database timeout option unset.
func Open(clusterFile string, transactionTimeout time.Duration) (fdb.Database, error) {
	if err := fdb.APIVersion(apiVersion); err != nil {
		slog.Error("foundationdb.open_failed", slog.Any("err", err))

		return fdb.Database{}, fmt.Errorf("fdb api version: %w", err)
	}

	database, err := fdb.OpenDatabase(clusterFile)
	if err != nil {
		slog.Error("foundationdb.open_failed", slog.Any("err", err))

		return fdb.Database{}, fmt.Errorf("fdb open: %w", err)
	}

	if transactionTimeout > 0 {
		if err := database.Options().SetTransactionTimeout(
			transactionTimeout.Milliseconds(),
		); err != nil {
			slog.Error("foundationdb.open_failed", slog.Any("err", err))

			return fdb.Database{}, fmt.Errorf(
				"fdb set transaction timeout %s: %w",
				transactionTimeout,
				err,
			)
		}
	}

	return database, nil
}
