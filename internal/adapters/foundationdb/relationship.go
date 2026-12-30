package foundationdb

import (
	"context"
	"encoding/json"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/domain/node"
	"goodkind.io/tack/internal/telemetry"
)

// RelationshipStore implements node.RelationshipRepository using FoundationDB.
// When searchWork is true, each relationship write schedules search access
// work and stamps it with a time from the clock. When writeFence is set,
// Add and Remove run the fence for the source node.
type RelationshipStore struct {
	db         fdb.Database
	clock      clock.Clock
	searchWork bool
	writeFence mutationFence
}

// NewRelationshipStore creates the relationship store. It schedules no
// search work until [Stores.EnableSearchWork] runs.
func NewRelationshipStore(db fdb.Database, source clock.Clock) *RelationshipStore {
	return &RelationshipStore{
		db:         db,
		clock:      source,
		searchWork: false,
		writeFence: fenceNodeMutation,
	}
}

// Add writes rel. When its encoded value differs from the stored value, the same
// transaction writes a change event with the old and new values.
func (s *RelationshipStore) Add(ctx context.Context, rel *node.Relationship) (err error) {
	defer telemetry.FDBOp(ctx, "store.relationship.add")(&err)
	return s.add(ctx, rel, false)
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
		func(tr fdb.Transaction) error {
			searchScheduleFailed = false
			changes.startAttempt()
			strict, err := s.fenceAttempt(ctx, tr, rel.OrgID, rel.SourceID)
			if err != nil {
				return err
			}

			if err := checkStrictRelationship(ctx, tr, strict, rel, memberTarget); err != nil {
				return err
			}

			if err := addRelationships(ctx, tr, []*node.Relationship{rel}, changes); err != nil {
				return err
			}

			if s.searchWork {
				if err := scheduleRelatedSearchWork(
					ctx,
					tr,
					s.clock.Now(),
					[]node.RelationshipChanges{
						{Add: []*node.Relationship{rel}, Remove: []*node.Relationship{}},
					},
				); err != nil {
					searchScheduleFailed = true
					return err
				}
			}

			return changes.append(ctx, tr)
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

// Remove clears one edge. It refuses to clear the source node's only
// hierarchy parent edge and returns an error that wraps domain.ErrFailedPrecondition.
// The same transaction writes a change event when the relationship exists.
func (s *RelationshipStore) Remove(
	ctx context.Context,
	orgID uuid.UUID,
	sourceID uuid.UUID,
	relationType string,
	targetID uuid.UUID,
) (err error) {
	defer telemetry.FDBOp(ctx, "store.relationship.remove")(&err)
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
		func(tr fdb.Transaction) error {
			searchScheduleFailed = false
			guardFailed = false
			changes.startAttempt()
			if err := refuseOnlyParentRemoval(
				ctx,
				tr,
				orgID,
				sourceID,
				relationType,
				targetID,
			); err != nil {
				guardFailed = true
				return err
			}

			if _, err := s.fenceAttempt(ctx, tr, orgID, sourceID); err != nil {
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
				tr,
				[]*node.Relationship{changed},
				changes,
			); err != nil {
				return err
			}

			if s.searchWork {
				if err := scheduleRelatedSearchWork(
					ctx,
					tr,
					s.clock.Now(),
					[]node.RelationshipChanges{
						{Add: []*node.Relationship{}, Remove: []*node.Relationship{changed}},
					},
				); err != nil {
					searchScheduleFailed = true
					return err
				}
			}

			return changes.append(ctx, tr)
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

func (s *RelationshipStore) ListBySource(
	ctx context.Context,
	orgID uuid.UUID,
	sourceID uuid.UUID,
	relationType string,
) (rels []*node.Relationship, err error) {
	defer telemetry.FDBOp(ctx, "store.relationship.list_by_source")(&err)
	pr, err := fdb.PrefixRange(relationshipPrefixBySource(orgID, sourceID, relationType))
	if err != nil {
		return nil, nodeOperationFailure(
			ctx,
			"create the relationship range of node "+sourceID.String(),
			err,
		)
	}

	begin := fdb.FirstGreaterOrEqual(pr.Begin)
	end := fdb.FirstGreaterOrEqual(pr.End)

	for {
		var kvs []fdb.KeyValue
		err = runNodeReadTransaction(
			ctx,
			s.db,
			"list relationships by source",
			func(tr fdb.Transaction) error {
				var readErr error
				kvs, readErr = tr.GetRange(
					fdb.SelectorRange{Begin: begin, End: end},
					fdb.RangeOptions{Limit: maxRelationshipPage},
				).GetSliceWithError()
				if readErr != nil {
					return searchReadFailure(
						ctx,
						"read relationships of node "+sourceID.String(),
						readErr,
					)
				}

				return nil
			},
		)
		if err != nil {
			return nil, err
		}

		rels = append(rels, decodeRelationships(kvs)...)
		if len(kvs) < maxRelationshipPage {
			return rels, nil
		}

		begin = fdb.FirstGreaterThan(kvs[len(kvs)-1].Key)
	}
}

// ListByTarget reads the reverse keys of targetID, which store empty values,
// and then reads the forward values in bounded page transactions.
func (s *RelationshipStore) ListByTarget(
	ctx context.Context,
	orgID uuid.UUID,
	targetID uuid.UUID,
	relationType string,
) (rels []*node.Relationship, err error) {
	defer telemetry.FDBOp(ctx, "store.relationship.list_by_target")(&err)
	revPR, err := fdb.PrefixRange(relationshipReversePrefixByTarget(orgID, targetID, relationType))
	if err != nil {
		return nil, nodeOperationFailure(
			ctx,
			"create the reverse relationship range of node "+targetID.String(),
			err,
		)
	}

	begin := fdb.FirstGreaterOrEqual(revPR.Begin)
	end := fdb.FirstGreaterOrEqual(revPR.End)

	for {
		var page []*node.Relationship
		var lastKey fdb.Key
		var count int
		err = runNodeReadTransaction(
			ctx,
			s.db,
			"list relationships by target",
			func(tr fdb.Transaction) error {
				var readErr error
				page, lastKey, count, readErr = readRelationshipsByTargetPage(
					ctx,
					tr,
					fdb.SelectorRange{Begin: begin, End: end},
					orgID,
					targetID,
				)

				return readErr
			},
		)
		if err != nil {
			return nil, err
		}

		rels = append(rels, page...)
		if count < maxRelationshipPage {
			return rels, nil
		}

		begin = fdb.FirstGreaterThan(lastKey)
	}
}

// readRelationshipsByTargetPage reads one bounded page of reverse keys in
// selection and issues parallel forward reads for their values inside tr.
// It skips a relationship if it cannot decode the key or parse its source ID.
// It also skips a relationship if the forward value is empty or it cannot read or decode it.
func readRelationshipsByTargetPage(
	ctx context.Context,
	tr fdb.Transaction,
	selection fdb.SelectorRange,
	orgID uuid.UUID,
	targetID uuid.UUID,
) ([]*node.Relationship, fdb.Key, int, error) {
	revKVs, err := tr.GetRange(
		selection,
		fdb.RangeOptions{Limit: maxRelationshipPage},
	).GetSliceWithError()
	if err != nil {
		return nil, nil, 0, searchReadFailure(
			ctx,
			"read relationships to node "+targetID.String(),
			err,
		)
	}

	futures := make([]fdb.FutureByteSlice, 0, len(revKVs))
	for _, kv := range revKVs {
		t, terr := tuple.Unpack(stripPrefix(kv.Key))
		if terr != nil || len(t) < 5 {
			continue
		}

		relType, _ := t[3].(string)
		sourceStr, _ := t[4].(string)
		sourceID, perr := uuid.Parse(sourceStr)
		if perr != nil {
			continue
		}

		futures = append(
			futures,
			tr.Get(fdb.Key(relationshipKey(orgID, sourceID, relType, targetID))),
		)
	}

	rs := make([]*node.Relationship, 0, len(futures))
	for _, future := range futures {
		fwd, err := future.Get()
		if err != nil || len(fwd) == 0 {
			continue
		}

		var rel node.Relationship
		if err := json.Unmarshal(fwd, &rel); err != nil {
			continue
		}

		rs = append(rs, &rel)
	}

	var lastKey fdb.Key
	if len(revKVs) > 0 {
		lastKey = revKVs[len(revKVs)-1].Key
	}

	return rs, lastKey, len(revKVs), nil
}

func decodeRelationships(kvs []fdb.KeyValue) []*node.Relationship {
	rels := make([]*node.Relationship, 0, len(kvs))
	for _, kv := range kvs {
		if len(kv.Value) == 0 {
			continue
		}

		var rel node.Relationship
		if err := json.Unmarshal(kv.Value, &rel); err != nil {
			continue
		}

		rels = append(rels, &rel)
	}

	return rels
}
