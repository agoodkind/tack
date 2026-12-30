package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// searchPendingWriteRecord stores one abandoned page write. The key includes
// the work class, organization, node, document ID, and index. The key does
// not include the generation. Claims of newer generations of the same
// document read the same record.
type searchPendingWriteRecord struct {
	DocumentID  string    `json:"document_id"`
	Index       string    `json:"index"`
	Ordinal     uint64    `json:"ordinal"`
	Generation  int64     `json:"generation"`
	AbandonedAt time.Time `json:"abandoned_at"`
	Deadline    time.Time `json:"deadline"`
}

// pendingWriteCheck contains the pending write found during page
// registration.
type pendingWriteCheck struct {
	// held is the matching document and index record while its deadline has
	// not passed.
	held *searchdomain.PendingWrite
	// expired is the matching document and index record that registration
	// clears at or after its deadline.
	expired *searchdomain.PendingWrite
}

func searchPendingWritePrefix(class searchdomain.WorkClass, orgID, nodeID uuid.UUID) []byte {
	return withPrefix(
		tuple.Tuple{keySearchPendingWrite, string(class), orgID.String(), nodeID.String()}.Pack(),
	)
}

// searchPendingWriteKey identifies one document's request to one physical
// index.
func searchPendingWriteKey(
	class searchdomain.WorkClass,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	documentID string,
	index string,
) []byte {
	return withPrefix(
		tuple.Tuple{
			keySearchPendingWrite,
			string(class),
			orgID.String(),
			nodeID.String(),
			documentID,
			index,
		}.Pack(),
	)
}

// recordPendingWrite adopts deployed per-node state before preserving
// pending. It retains the later original deadline for the same document and
// index.
func recordPendingWrite(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	pending searchdomain.PendingWrite,
) error {
	if err := adoptPendingWrite(ctx, transaction, work); err != nil {
		return err
	}

	return storePendingWrite(ctx, transaction, work, pending)
}

// clearPendingWrite clears only the completed document/index identity.
func clearPendingWrite(
	transaction fdb.Transaction,
	class searchdomain.WorkClass,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	documentID string,
	index string,
) {
	transaction.Clear(fdb.Key(searchPendingWriteKey(class, orgID, nodeID, documentID, index)))
}

// Clear both deployed and document/index keys when their owning work is
// removed.
func clearPendingWrites(tr fdb.Transaction, class searchdomain.WorkClass, orgID, nodeID uuid.UUID) {
	prefix := searchPendingWritePrefix(class, orgID, nodeID)
	end := append(append([]byte(nil), prefix...), rangeEndByte)
	tr.ClearRange(fdb.KeyRange{
		Begin: fdb.Key(prefix),
		End:   fdb.Key(end),
	})
}
