package foundationdb

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// orphanScanPageSize bounds the resolution records that one orphan scan
// transaction reads.
const orphanScanPageSize = 100

// OrphanNode identifies one node of a type that lists CanLiveUnder types and
// has no child_of edge to another existing node of its organization.
type OrphanNode struct {
	ID       uuid.UUID `json:"id"`
	OrgID    uuid.UUID `json:"org_id"`
	NodeType string    `json:"node_type"`
}

// ParentEdge identifies a child_of edge that an operator selected for
// repair.
type ParentEdge struct {
	NodeID   uuid.UUID `json:"node_id"`
	OrgID    uuid.UUID `json:"org_id"`
	TargetID uuid.UUID `json:"target_id"`
}

// OrphanPage reports one page of the orphan scan. Scanned counts the
// resolution records the page read. Next is the cursor of the following
// page, or empty after the last page.
type OrphanPage struct {
	Scanned          int
	Orphans          []OrphanNode
	ExtraParentEdges []ParentEdge
	Next             string
}

// orphanCandidate is one scanned node of a type that requires a parent.
type orphanCandidate struct {
	node OrphanNode
}

// ScanOrphans reads one page of node resolution records of every
// organization after cursor.
//
// It returns the nodes without a hierarchy parent and refuses ambiguous
// parents. One read transaction reads the page and the node types. Each
// candidate then reads its child_of edges in bounded pages, one read
// transaction per page.
//
//   - An empty cursor starts at the first resolution key.
func (s *NodeDeleteStore) ScanOrphans(
	ctx context.Context,
	cursor string,
) (OrphanPage, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.orphan_scan")(&operationErr)
	page, operationErr := s.scanOrphans(ctx, cursor)

	return page, operationErr
}

// readOrphanCandidates reads up to orphanScanPageSize resolution records
// after cursor and returns the nodes of a type that lists CanLiveUnder
// types.
func readOrphanCandidates(
	ctx context.Context,
	transaction fdb.Transaction,
	cursor string,
) (OrphanPage, []orphanCandidate, error) {
	keyRange, err := fdb.PrefixRange(withPrefix(tuple.Tuple{keyNodeResolve}.Pack()))
	if err != nil {
		return OrphanPage{}, nil, nodeOperationFailure(ctx, "create node resolution range", err)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if cursor != "" {
		lastKey, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil {
			return OrphanPage{}, nil, nodeOperationFailure(
				ctx,
				"decode orphan scan cursor",
				decodeErr,
			)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(lastKey))
	}

	selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
	items, err := transaction.GetRange(
		selection,
		fdb.RangeOptions{Limit: orphanScanPageSize + 1},
	).GetSliceWithError()
	if err != nil {
		return OrphanPage{}, nil, searchReadFailure(ctx, "read node resolution page", err)
	}

	page := OrphanPage{
		Scanned:          min(len(items), orphanScanPageSize),
		Orphans:          nil,
		ExtraParentEdges: nil,
		Next:             "",
	}
	if len(items) > orphanScanPageSize {
		items = items[:orphanScanPageSize]
		page.Next = base64.RawURLEncoding.EncodeToString(items[len(items)-1].Key)
	}

	kindsByOrg := make(map[uuid.UUID]map[string]*node.Type)

	candidates := make([]orphanCandidate, 0, len(items))
	for _, item := range items {
		candidate, required, err := decodeOrphanCandidate(ctx, transaction, item, kindsByOrg)
		if err != nil {
			return OrphanPage{}, nil, err
		}

		if required {
			candidates = append(candidates, candidate)
		}
	}

	return page, candidates, nil
}

func (s *NodeDeleteStore) scanOrphans(
	ctx context.Context,
	cursor string,
) (OrphanPage, error) {
	var page OrphanPage
	var err error
	var candidates []orphanCandidate
	err = runNodeReadTransaction(
		ctx,
		s.nodes.db,
		"scan orphan nodes",
		func(tr fdb.Transaction) error {
			var readErr error
			page, candidates, readErr = readOrphanCandidates(ctx, tr, cursor)

			return readErr
		},
	)
	empty := OrphanPage{Scanned: 0, Orphans: nil, ExtraParentEdges: nil, Next: ""}
	if err != nil {
		return empty, err
	}

	page.Orphans, page.ExtraParentEdges = []OrphanNode{}, []ParentEdge{}

	for _, candidate := range candidates {
		targets, hasParent, parentErr := s.readParentEdges(ctx, candidate)
		if parentErr != nil {
			return empty, parentErr
		}

		if !hasParent {
			page.Orphans = append(page.Orphans, candidate.node)

			continue
		}

		if len(targets) > 1 {
			return empty, nodeOperationFailure(
				ctx,
				"scan parent of node "+candidate.node.ID.String(),
				fmt.Errorf(
					"multiple child_of targets require an explicit parent selection: %w",
					node.ErrNoHierarchyParent,
				),
			)
		}
	}

	return page, nil
}
