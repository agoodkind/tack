package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"

	"goodkind.io/tack/core/domain/node"
)

// readRelationshipValues reads the stored forward value of each relationship
// inside tr. It starts all reads before waiting for their results and
// returns a nil entry for each relationship that does not exist.
func readRelationshipValues(
	ctx context.Context,
	transaction fdb.Transaction,
	relationships []*node.Relationship,
) ([][]byte, error) {
	futures := make([]fdb.FutureByteSlice, 0, len(relationships))
	for _, relationship := range relationships {
		futures = append(
			futures,
			transaction.Get(
				fdb.Key(
					relationshipKey(
						relationship.OrgID,
						relationship.SourceID,
						relationship.RelationType,
						relationship.TargetID,
					),
				),
			),
		)
	}

	values := make([][]byte, 0, len(relationships))

	for position, future := range futures {
		value, err := future.Get()
		if err != nil {
			relationship := relationships[position]

			return nil, searchReadFailure(
				ctx,
				"read relationship "+relationship.SourceID.String()+" "+relationship.RelationType+" "+
					relationship.TargetID.String(),
				err,
			)
		}

		values = append(values, value)
	}

	return values, nil
}
