package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// RelationshipStore implements node.RelationshipRepository using
// FoundationDB. When searchWork is true, each relationship write schedules
// search access work and stamps it with a time from the clock. When
// writeFence is set, Add and Remove run the fence for the source node.
type RelationshipStore struct {
	db         fdb.Database
	clock      clock.Clock
	searchWork bool
	writeFence mutationFence
}

// NewRelationshipStore creates the relationship store.
//
// It schedules no search work until [Stores.EnableSearchWork] runs.
//
//   - The store can add an edge before search starts.
func NewRelationshipStore(db fdb.Database, source clock.Clock) *RelationshipStore {
	return &RelationshipStore{
		db:         db,
		clock:      source,
		searchWork: false,
		writeFence: fenceNodeMutation,
	}
}

// Add writes rel.
//
// When its encoded value differs from the stored value, the same
// transaction writes a change event with the old and new values.
//
//   - A new edge creates a reverse entry for its target.
func (s *RelationshipStore) Add(ctx context.Context, rel *node.Relationship) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.relationship.add")(&operationErr)
	operationErr = s.add(ctx, rel, false)

	return operationErr
}

// add runs the write fence for rel.SourceID, runs checkStrictRelationship
// with memberTarget, and writes rel in one transaction. In that transaction,
// it also schedules search work when search work is enabled and writes the
// change event.
func (s *RelationshipStore) add(
	ctx context.Context,
	rel *node.Relationship,
	memberTarget bool,
) error {
	changes, err := beginMutationAudit(ctx, rel.OrgID)
	if err != nil {
		return err
	}

	searchScheduleFailed := false
	err = runNodeMutation(
		ctx,
		s.db,
		"add relationship "+rel.RelationType,
		func(transaction fdb.Transaction) error {
			searchScheduleFailed = false
			changes.startAttempt()
			strict, err := s.fenceAttempt(ctx, transaction, rel.OrgID, rel.SourceID)
			if err != nil {
				return err
			}

			if err := checkStrictRelationship(
				ctx,
				transaction,
				strict,
				rel,
				memberTarget,
			); err != nil {
				return err
			}

			if err := addRelationships(
				ctx,
				transaction,
				[]*node.Relationship{rel},
				changes,
			); err != nil {
				return err
			}

			if s.searchWork {
				if err := scheduleRelatedSearchWork(
					ctx,
					transaction,
					s.clock.Now(),
					[]node.RelationshipChanges{
						{Add: []*node.Relationship{rel}, Remove: []*node.Relationship{}},
					},
				); err != nil {
					searchScheduleFailed = true

					return err
				}
			}

			return changes.append(ctx, transaction)
		},
	)
	if err != nil {
		if searchScheduleFailed {
			logSearchScheduleFailure(ctx, err, rel.SourceID, rel.TargetID)
		} else {
			logRelationshipFailure(ctx, "relationship.add_failed", err, rel.SourceID, rel.TargetID)
		}

		return err
	}

	changes.finish(ctx)

	return nil
}
