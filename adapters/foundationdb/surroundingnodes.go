package foundationdb

import (
	"context"
	"slices"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// initializeSearchAccess records the authority's current write versions for
// a node that does not yet have access state. Its keys stay empty until the
// first access work compiles and records them. Content work compiles keys
// for these versions when it reads pages. It starts page access tracking
// only when the node does not have an issued page document.
func initializeSearchAccess(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) error {
	var existing searchAccessRecord
	found, err := readSearchRecord(ctx, transaction, searchAccessKey(orgID, nodeID), &existing)
	if err != nil || found {
		return err
	}

	rollout, err := readRollout(ctx, transaction, orgID)
	if err != nil {
		return err
	}

	issued, err := hasIssuedDocuments(ctx, transaction, orgID, nodeID)
	if err != nil {
		return err
	}

	return writeSearchRecord(
		ctx,
		transaction,
		searchAccessKey(orgID, nodeID),
		searchAccessRecord{
			Access: node.SearchAccess{
				Versions:   slices.Clone(rollout.WriteVersions),
				Keys:       []string{},
				Generation: 0,
			},
			PagesPending:      false,
			DependentsPending: false,
			PageAccess:        nil,
			PageAccessTracked: !issued,
		},
	)
}

// scheduleRelatedSearchWork schedules access work for both endpoints of
// every changed relationship and records one permission event for each
// changed authority. The access worker uses the registered policy to compile
// each endpoint. This code never interprets a relationship type.
func scheduleRelatedSearchWork(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	changes []node.RelationshipChanges,
) error {
	scheduled := make(map[[2]uuid.UUID]struct{})
	authorities := make(map[uuid.UUID]struct{})

	for _, change := range changes {
		relationships := append(append([]*node.Relationship{}, change.Add...), change.Remove...)
		for _, relationship := range relationships {
			if relationship == nil {
				continue
			}

			if _, recorded := authorities[relationship.OrgID]; !recorded {
				authorities[relationship.OrgID] = struct{}{}
				addPermissionEvent(transaction, relationship.OrgID)
			}

			for _, nodeID := range []uuid.UUID{relationship.SourceID, relationship.TargetID} {
				identity := [2]uuid.UUID{relationship.OrgID, nodeID}
				if _, exists := scheduled[identity]; exists || nodeID == uuid.Nil {
					continue
				}

				scheduled[identity] = struct{}{}
				if err := scheduleExistingSearchChange(
					ctx,
					transaction,
					now,
					relationship.OrgID,
					nodeID,
					searchChangeAccess,
				); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

// scheduleExistingSearchChange schedules work only while the node's
// resolution record exists in this transaction.
func scheduleExistingSearchChange(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	change searchChange,
) error {
	resolved, err := transaction.Get(fdb.Key(nodeResolveKey(nodeID))).Get()
	if err != nil {
		return searchReadFailure(
			ctx,
			"read node resolution "+nodeID.String()+" for search scheduling",
			err,
		)
	}

	if len(resolved) == 0 {
		return nil
	}

	_, err = scheduleSearchChange(ctx, transaction, now, orgID, nodeID, change)

	return err
}
