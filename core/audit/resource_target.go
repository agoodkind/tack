package audit

import (
	"strings"

	"github.com/google/uuid"
)

const (
	// EventURIPrefix is the prefix of the resource URI for one audit event.
	EventURIPrefix = "tack:audit-event/"
	// AuditOrgURIPrefix is the prefix of the resource URI for the ledger rows
	// of one organization.
	AuditOrgURIPrefix = "tack:audit-org/"
	// NodeURIPrefix is the prefix of the resource URI for one node.
	NodeURIPrefix = "tack:node/"
	// OrgURIPrefix is the prefix of the resource URI for one organization.
	OrgURIPrefix = "tack:org/"
	// APIAccessURIPrefix is the prefix of the resource URI for one API token
	// record.
	APIAccessURIPrefix = "tack:api_token/"
	// InvalidURISegment is the URI segment that replaces an identifier that is
	// not a UUID.
	InvalidURISegment = "invalid"
)

// ResourceTarget returns a resource audit target for uri.
//
// The target stores uri as its URI and sets its kind to
// TargetKindResource. The other fields are empty or zero UUIDs.
//
// Example:
//
//	target := ResourceTarget("tack:org/example")
//	fmt.Println(target.Kind, target.URI) // "resource tack:org/example"
func ResourceTarget(uri string) Target {
	return Target{
		Kind:         TargetKindResource,
		NodeType:     "",
		Reference:    "",
		Name:         "",
		URI:          uri,
		RelationType: "",
		ID:           uuid.Nil,
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,
	}
}

// CanonicalUUID returns the canonical UUID string for value.
//
// CanonicalUUID trims surrounding whitespace before parsing value. It
// returns an empty string when parsing fails.
//
// Example:
//
//	id := CanonicalUUID(" 0195f2c0-7a8e-7000-8000-000000000001 ")
//	fmt.Println(id) // "0195f2c0-7a8e-7000-8000-000000000001"
func CanonicalUUID(value string) string {
	id, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return ""
	}

	return id.String()
}

// ResourceURI returns a resource URI for prefix and value.
//
// ResourceURI appends the canonical UUID form of value to prefix. When
// value is not a UUID, ResourceURI appends InvalidURISegment instead.
//
// Example:
//
//	uri := ResourceURI(NodeURIPrefix, "not-a-uuid")
//	fmt.Println(uri) // "tack:node/invalid"
func ResourceURI(prefix, value string) string {
	id := CanonicalUUID(value)
	if id == "" {
		return prefix + InvalidURISegment
	}

	return prefix + id
}
