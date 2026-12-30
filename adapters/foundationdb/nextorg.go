package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
)

// nextOrganizations returns at most projectionSweepOrganizations IDs of
// organizations that store a node type, in key order after cursor.
// Each organization requires one range read of one key. It reports
// completion when a range read does not find another organization.
func nextOrganizations(
	ctx context.Context,
	transaction fdb.Transaction,
	cursor string,
) ([]uuid.UUID, bool, error) {
	family, err := fdb.PrefixRange(withPrefix(tuple.Tuple{keyNodeTypeDef}.Pack()))
	if err != nil {
		return nil, false, searchReadFailure(ctx, "create node type range", err)
	}

	begin := family.Begin.FDBKey()
	if cursor != "" {
		orgID, parseErr := uuid.Parse(cursor)
		if parseErr != nil {
			return nil, false, searchReadFailure(ctx, "parse projection sweep cursor", parseErr)
		}

		if begin, err = afterOrganization(ctx, orgID); err != nil {
			return nil, false, err
		}
	}

	organizations := make([]uuid.UUID, 0, projectionSweepOrganizations)
	for len(organizations) < projectionSweepOrganizations {
		items, readErr := transaction.GetRange(
			fdb.KeyRange{Begin: begin, End: family.End},
			fdb.RangeOptions{Limit: 1},
		).GetSliceWithError()
		if readErr != nil {
			return nil, false, searchReadFailure(
				ctx,
				"read node type of next organization",
				readErr,
			)
		}

		if len(items) == 0 {
			return organizations, true, nil
		}

		orgID, decodeErr := keyOrganization(ctx, items[0].Key)
		if decodeErr != nil {
			return nil, false, decodeErr
		}

		organizations = append(organizations, orgID)
		if begin, err = afterOrganization(ctx, orgID); err != nil {
			return nil, false, err
		}
	}

	return organizations, false, nil
}

// afterOrganization returns the first key after every node type key of
// orgID.
func afterOrganization(ctx context.Context, orgID uuid.UUID) (fdb.Key, error) {
	end, err := fdb.Strinc(nodeTypeDefPrefix(orgID))
	if err != nil {
		return nil, searchReadFailure(
			ctx,
			"compute node type range end of organization "+orgID.String(),
			err,
		)
	}

	return fdb.Key(end), nil
}

// keyOrganization decodes the organization ID in the second tuple element
// of a node type key.
func keyOrganization(ctx context.Context, key fdb.Key) (uuid.UUID, error) {
	values, err := tuple.Unpack(stripPrefix(key))
	if err != nil {
		return uuid.Nil, searchReadFailure(ctx, "unpack node type key", err)
	}

	if len(values) < projectionOrgFields {
		return uuid.Nil, searchReadFailure(
			ctx,
			"decode node type key",
			errNodeTypeKeyHasNoOrganization,
		)
	}

	text, isText := values[1].(string)
	orgID, parseErr := uuid.Parse(text)
	if !isText || parseErr != nil {
		return uuid.Nil, searchReadFailure(
			ctx,
			"decode node type key",
			errNodeTypeKeyOrganizationIsNotAUUID,
		)
	}

	return orgID, nil
}
