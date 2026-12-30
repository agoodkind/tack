package ops

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

// readRepairSnapshot reads the mutation snapshot of the repaired node. It
// requires the snapshot primary digest and metadata epoch to equal the
// frozen values and returns an error that wraps [domain.ErrConflict]
// otherwise.
func readRepairSnapshot(
	ctx context.Context,
	mutator node.Mutator,
	entry NodeIntegrityEntry,
	frozen repairFrozen,
) (node.MutationSnapshot, node.SchemaSnapshot, error) {
	snapshot, schema, err := readNodeSnapshot(ctx, mutator, entry, frozen.orgID, entry.NodeID)
	if err != nil {
		return snapshot, schema, err
	}

	if !snapshot.Exists || snapshot.PrimaryDigest != frozen.primaryDigest {
		return snapshot, schema, repairRefused(
			ctx,
			entry,
			"the current primary record differs from the frozen source",
			domain.ErrConflict,
		)
	}

	if schema.MetadataEpoch != frozen.metadataEpoch {
		return snapshot, schema, repairRefused(
			ctx,
			entry,
			"the metadata epoch changed after the freeze",
			domain.ErrConflict,
		)
	}

	return snapshot, schema, nil
}

func readNodeSnapshot(
	ctx context.Context,
	mutator node.Mutator,
	entry NodeIntegrityEntry,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (node.MutationSnapshot, node.SchemaSnapshot, error) {
	snapshot, schema, err := mutator.ReadMutationSnapshot(ctx, orgID, nodeID)
	if err != nil {
		wrapped := fmt.Errorf(
			"read the mutation snapshot of node %s for repair %s: %w",
			nodeID,
			entry.RepairID,
			err,
		)
		slog.ErrorContext(
			ctx,
			"repair.snapshot.read_failed",
			slog.String("err", wrapped.Error()),
			slog.String("repair_id", entry.RepairID),
		)

		return snapshot, schema, wrapped
	}

	return snapshot, schema, nil
}

// frozenGraphRecords returns the frozen primary digests of the resulting
// parent chain and the added edge targets in node ID order. It omits a
// node that the freeze did not find in the organization.
func frozenGraphRecords(ctx context.Context, entry NodeIntegrityEntry) ([]node.GraphRecord, error) {
	wanted := map[uuid.UUID]bool{}

	for _, nodeID := range entry.Source.Chain {
		wanted[nodeID] = true
	}

	for _, edge := range entry.Result.AddEdges {
		wanted[edge.TargetID] = true
	}

	records := []node.GraphRecord{}

	for _, related := range entry.Source.Related {
		if !wanted[related.NodeID] || related.PrimaryDigest == "" {
			continue
		}

		digest, err := decodeRepairDigest(related.PrimaryDigest)
		if err != nil {
			return nil, repairRefused(ctx, entry, err.Error(), domain.ErrInvalidArgument)
		}

		records = append(records, node.GraphRecord{NodeID: related.NodeID, PrimaryDigest: digest})
	}

	sortGraphRecords(records)

	return records, nil
}

func sortGraphRecords(records []node.GraphRecord) {
	slices.SortFunc(
		records,
		func(left, right node.GraphRecord) int {
			return strings.Compare(left.NodeID.String(), right.NodeID.String())
		},
	)
}

func repairRefused(
	ctx context.Context,
	entry NodeIntegrityEntry,
	reason string,
	sentinel error,
) error {
	wrapped := fmt.Errorf(
		"repair %s for node %s: %s: %w",
		entry.RepairID,
		entry.NodeID,
		reason,
		sentinel,
	)
	slog.ErrorContext(
		ctx,
		"repair.refused",
		slog.String("err", wrapped.Error()),
		slog.String("repair_id", entry.RepairID),
		slog.String("node_id", entry.NodeID.String()),
	)

	return wrapped
}

func repairMutationFailure(
	ctx context.Context,
	entry NodeIntegrityEntry,
	operation string,
	err error,
) error {
	wrapped := fmt.Errorf(
		"%s for repair %s of node %s: %w",
		operation,
		entry.RepairID,
		entry.NodeID,
		err,
	)
	slog.ErrorContext(
		ctx,
		"repair.mutation_failed",
		slog.String("err", wrapped.Error()),
		slog.String("repair_id", entry.RepairID),
		slog.String("operation", operation),
	)

	return wrapped
}
