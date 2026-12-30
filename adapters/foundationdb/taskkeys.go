package foundationdb

import (
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
)

func searchGenerationKey(orgID, nodeID uuid.UUID) []byte {
	return withPrefix(tuple.Tuple{keySearchGeneration, orgID.String(), nodeID.String()}.Pack())
}

func searchRevisionKey(orgID, nodeID uuid.UUID) []byte {
	return withPrefix(tuple.Tuple{keySearchRevision, orgID.String(), nodeID.String()}.Pack())
}

func searchWorkKey(class string, bucket int, orgID, nodeID uuid.UUID) []byte {
	return withPrefix(
		tuple.Tuple{keySearchWork, class, bucket, orgID.String(), nodeID.String()}.Pack(),
	)
}

// searchAgeKey orders one pending work record by its enqueue time inside its
// class and bucket.
func searchAgeKey(class string, bucket int, enqueuedAt time.Time, orgID, nodeID uuid.UUID) []byte {
	return withPrefix(
		tuple.Tuple{
			keySearchAge,
			class,
			bucket,
			enqueuedAt.UnixNano(),
			orgID.String(),
			nodeID.String(),
		}.Pack(),
	)
}

func searchAgePrefix(class string, bucket int) []byte {
	return withPrefix(tuple.Tuple{keySearchAge, class, bucket}.Pack())
}

// searchAgeClassPrefix returns the key prefix of every age key of one work
// class in every bucket. An age key has the tuple (search_age, class,
// bucket, enqueuedAtUnixNano, orgID, nodeID).
func searchAgeClassPrefix(class string) []byte {
	return withPrefix(tuple.Tuple{keySearchAge, class}.Pack())
}

func searchClaimKey(class string, bucket int, orgID, nodeID uuid.UUID) []byte {
	return withPrefix(
		tuple.Tuple{keySearchClaim, class, bucket, orgID.String(), nodeID.String()}.Pack(),
	)
}

func searchCursorKey(class string, orgID, nodeID uuid.UUID) []byte {
	return withPrefix(tuple.Tuple{keySearchCursor, class, orgID.String(), nodeID.String()}.Pack())
}

// searchIssuedOrgPrefix returns the key prefix of every issued document of
// one organization.
func searchIssuedOrgPrefix(orgID uuid.UUID) []byte {
	return withPrefix(tuple.Tuple{keySearchIssued, orgID.String()}.Pack())
}

func searchIssuedPrefix(orgID, nodeID uuid.UUID) []byte {
	return withPrefix(tuple.Tuple{keySearchIssued, orgID.String(), nodeID.String()}.Pack())
}

func searchIssuedRevisionPrefix(orgID, nodeID uuid.UUID, revision int64) []byte {
	return withPrefix(
		tuple.Tuple{keySearchIssued, orgID.String(), nodeID.String(), revision}.Pack(),
	)
}

func searchIssuedOrdinalPrefix(orgID, nodeID uuid.UUID, revision int64, ordinal uint64) []byte {
	return withPrefix(
		tuple.Tuple{keySearchIssued, orgID.String(), nodeID.String(), revision, ordinal}.Pack(),
	)
}

// searchIssuedKey identifies one registered page by revision, ordinal, and
// projection version. Two owners that register the same ordinal of one
// revision under different projections record two document IDs.
func searchIssuedKey(
	orgID uuid.UUID,
	nodeID uuid.UUID,
	revision int64,
	ordinal uint64,
	projection string,
) []byte {
	return withPrefix(
		tuple.Tuple{
			keySearchIssued,
			orgID.String(),
			nodeID.String(),
			revision,
			ordinal,
			projection,
		}.Pack(),
	)
}
