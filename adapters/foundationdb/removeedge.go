package foundationdb

import (
	"context"
	"encoding/json"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// Remove clears one edge.
//
// It refuses to clear the source node's only hierarchy parent edge and
// returns an error that wraps domain.ErrFailedPrecondition. The same
// transaction writes a change event when the relationship exists.
//
//   - A node keeps its only hierarchy parent.
func (s *RelationshipStore) Remove(
	ctx context.Context,
	orgID uuid.UUID,
	sourceID uuid.UUID,
	relationType string,
	targetID uuid.UUID,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.relationship.remove")(&operationErr)
	operationErr = s.remove(ctx, orgID, sourceID, relationType, targetID)

	return operationErr
}

func (s *RelationshipStore) remove(
	ctx context.Context,
	orgID uuid.UUID,
	sourceID uuid.UUID,
	relationType string,
	targetID uuid.UUID,
) error {
	changes, err := beginMutationAudit(ctx, orgID)
	if err != nil {
		return err
	}

	searchScheduleFailed := false
	guardFailed := false
	err = runNodeMutation(
		ctx,
		s.db,
		"remove relationship "+relationType,
		func(transaction fdb.Transaction) error {
			searchScheduleFailed = false
			guardFailed = false
			changes.startAttempt()
			if err := refuseOnlyParentRemoval(
				ctx,
				transaction,
				orgID,
				sourceID,
				relationType,
				targetID,
			); err != nil {
				guardFailed = true

				return err
			}

			if _, err := s.fenceAttempt(ctx, transaction, orgID, sourceID); err != nil {
				return err
			}

			changed := &node.Relationship{
				OrgID:        orgID,
				SourceID:     sourceID,
				RelationType: relationType,
				TargetID:     targetID,
				CreatedBy:    uuid.Nil,
				CreatedAt:    time.Time{},
				Props:        map[string]json.RawMessage{},
			}
			if err := removeRelationships(
				ctx,
				transaction,
				[]*node.Relationship{changed},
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
						{Add: []*node.Relationship{}, Remove: []*node.Relationship{changed}},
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
			logSearchScheduleFailure(ctx, err, sourceID, targetID)
		} else if !guardFailed || !searchFailureWasLogged(err) {
			logRelationshipFailure(ctx, "relationship.remove_failed", err, sourceID, targetID)
		}

		return err
	}

	changes.finish(ctx)

	return nil
}
