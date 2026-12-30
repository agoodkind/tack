package foundationdb

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
)

// searchRolloutAffectedLimit is the largest number of affected nodes one
// affected pass step verifies.
const searchRolloutAffectedLimit = 256

const (
	// rolloutAffectedMarker is the key element for affected set entries.
	rolloutAffectedMarker = "affected"
	// rolloutAffectedCountMarker is the key element for the recording counter.
	rolloutAffectedCountMarker = "affected_count"
	// rolloutAffectedCollectMarker is the key element for the collection key.
	rolloutAffectedCollectMarker = "affected_collect"
	// rolloutAffectedKeyElements is the number of tuple elements in an affected
	// set entry key: the key family, the authority, the marker, the rollout
	// generation, and the node.
	rolloutAffectedKeyElements = 5
)

// rolloutAffectedPresent is the stored value of an affected set entry.
var rolloutAffectedPresent = []byte{1}

// rolloutAffectedIncrement is the atomic add operand for the integer 1 in
// little endian byte order.
var rolloutAffectedIncrement = []byte{1, 0, 0, 0, 0, 0, 0, 0}

func searchRolloutAffectedPrefix(authorityID uuid.UUID, generation int64) []byte {
	return withPrefix(
		tuple.Tuple{
			keySearchRollout,
			authorityID.String(),
			rolloutAffectedMarker,
			generation,
		}.Pack(),
	)
}

func searchRolloutAffectedKey(authorityID uuid.UUID, generation int64, nodeID uuid.UUID) []byte {
	return withPrefix(
		tuple.Tuple{
			keySearchRollout,
			authorityID.String(),
			rolloutAffectedMarker,
			generation,
			nodeID.String(),
		}.Pack(),
	)
}

func searchRolloutAffectedCountKey(authorityID uuid.UUID, generation int64) []byte {
	return withPrefix(
		tuple.Tuple{
			keySearchRollout,
			authorityID.String(),
			rolloutAffectedCountMarker,
			generation,
		}.Pack(),
	)
}

func searchRolloutAffectedCollectKey(authorityID uuid.UUID) []byte {
	return withPrefix(
		tuple.Tuple{keySearchRollout, authorityID.String(), rolloutAffectedCollectMarker}.Pack(),
	)
}

// startRolloutCollecting writes the collection key with the rollout
// generation when the rollout enters verifying.
func startRolloutCollecting(tr fdb.Transaction, authorityID uuid.UUID, generation int64) {
	tr.Set(fdb.Key(searchRolloutAffectedCollectKey(authorityID)), tuple.Tuple{generation}.Pack())
}

// stopRolloutCollecting clears the collection key and one generation's
// affected set and recording counter.
func stopRolloutCollecting(
	ctx context.Context,
	transaction fdb.Transaction,
	authorityID uuid.UUID,
	generation int64,
) error {
	transaction.Clear(fdb.Key(searchRolloutAffectedCollectKey(authorityID)))

	return clearRolloutAffected(ctx, transaction, authorityID, generation)
}

// recordRolloutAffected records one node in the affected set inside the
// transaction that schedules its access work while the collection key
// exists. It writes the entry without reading it and adds one to the
// recording counter with an atomic add without reading the counter.
func recordRolloutAffected(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) error {
	encoded, err := transaction.Get(fdb.Key(searchRolloutAffectedCollectKey(orgID))).Get()
	if err != nil {
		return searchReadFailure(
			ctx,
			"read affected node collection of authority "+orgID.String(),
			err,
		)
	}

	if len(encoded) == 0 {
		return nil
	}

	generation, err := unpackCounter(ctx, encoded)
	if err != nil {
		return searchReadFailure(
			ctx,
			"decode affected node collection of authority "+orgID.String(),
			err,
		)
	}

	transaction.Set(
		fdb.Key(searchRolloutAffectedKey(orgID, generation, nodeID)),
		rolloutAffectedPresent,
	)
	transaction.Add(
		fdb.Key(searchRolloutAffectedCountKey(orgID, generation)),
		rolloutAffectedIncrement,
	)

	return nil
}

// readRolloutAffectedCount reads the recording counter of one rollout
// generation.
func readRolloutAffectedCount(
	ctx context.Context,
	tr fdb.ReadTransaction,
	authorityID uuid.UUID,
	generation int64,
) (int64, error) {
	encoded, err := tr.Get(fdb.Key(searchRolloutAffectedCountKey(authorityID, generation))).Get()
	if err != nil {
		return 0, searchReadFailure(
			ctx,
			"read affected node count of authority "+authorityID.String(),
			err,
		)
	}

	if len(encoded) == 0 {
		return 0, nil
	}

	if len(encoded) != counterBytes {
		return 0, searchReadFailure(
			ctx,
			"decode affected node count of authority "+authorityID.String(),
			fmt.Errorf("%w %d bytes", errCounterHas, len(encoded)),
		)
	}

	value := binary.LittleEndian.Uint64(encoded)
	if value > math.MaxInt64 {
		return 0, searchReadFailure(
			ctx,
			"decode affected node count of authority "+authorityID.String(),
			fmt.Errorf("counter %d %w", value, errOverflows),
		)
	}

	return int64(value), nil
}
