package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// stagedWarningVersion identifies the revision, generation, and projection
// of one staged warning set.
type stagedWarningVersion struct {
	Revision   int64  `json:"revision"`
	Generation int64  `json:"generation"`
	Projection string `json:"projection"`
}

func searchWarningPrefix(orgID, nodeID uuid.UUID) []byte {
	return withPrefix(tuple.Tuple{keySearchWarning, orgID.String(), nodeID.String()}.Pack())
}

func searchWarningKey(orgID, nodeID uuid.UUID, propertyName string) []byte {
	return withPrefix(
		tuple.Tuple{keySearchWarning, orgID.String(), nodeID.String(), propertyName}.Pack(),
	)
}

// searchWarningFamilyPrefix returns the prefix for verified warning keys
// across all organizations.
func searchWarningFamilyPrefix() []byte {
	return withPrefix(tuple.Tuple{keySearchWarning}.Pack())
}

func searchWarningRevisionKey(orgID, nodeID uuid.UUID) []byte {
	return withPrefix(tuple.Tuple{keySearchWarningRevision, orgID.String(), nodeID.String()}.Pack())
}

func stagedWarningPrefix(class string, orgID, nodeID uuid.UUID) []byte {
	return withPrefix(
		tuple.Tuple{keySearchWarningStaged, class, orgID.String(), nodeID.String()}.Pack(),
	)
}

func stagedWarningKey(class string, orgID, nodeID uuid.UUID, propertyName string) []byte {
	return withPrefix(
		tuple.Tuple{
			keySearchWarningStaged,
			class,
			orgID.String(),
			nodeID.String(),
			propertyName,
		}.Pack(),
	)
}

func stagedWarningVersionKey(class string, orgID, nodeID uuid.UUID) []byte {
	return withPrefix(
		tuple.Tuple{keySearchWarningStagedVersion, class, orgID.String(), nodeID.String()}.Pack(),
	)
}

// stagePropertyWarnings replaces the staged warnings for the claimed work
// class with the diagnostics from page ordinal 0. It ignores later pages,
// which repeat the revision's diagnostics.
func stagePropertyWarnings(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	page node.ContentPage,
	revision int64,
) error {
	if page.Ordinal != 0 {
		return nil
	}

	class := string(work.Class)
	if err := clearPrefixRange(
		ctx,
		transaction,
		stagedWarningPrefix(class, work.OrgID, work.NodeID),
	); err != nil {
		return err
	}

	for _, diagnostic := range page.Diagnostics {
		if err := writeWarningValue(
			ctx,
			transaction,
			stagedWarningKey(class, work.OrgID, work.NodeID, diagnostic.PropertyName),
			diagnostic,
		); err != nil {
			return err
		}
	}

	return writeWarningValue(
		ctx,
		transaction,
		stagedWarningVersionKey(class, work.OrgID, work.NodeID),
		stagedWarningVersion{
			Revision:   revision,
			Generation: work.Generation,
			Projection: page.ProjectionVersion,
		},
	)
}

func writeWarningValue[V node.PropertyDiagnostic | stagedWarningVersion](
	ctx context.Context,
	transaction fdb.Transaction,
	key []byte,
	value V,
) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return searchReadFailure(ctx, "encode search warning", err)
	}

	transaction.Set(fdb.Key(key), encoded)

	return nil
}
