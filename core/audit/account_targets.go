package audit

import "github.com/google/uuid"

const (
	userTargetPrefix = "tack:user/"
	memberRelation   = "org_member"
)

// UserTarget returns a resource audit target for userID.
//
// The target uses userID as its ID and appends its string form to
// userTargetPrefix for the URI. The other target fields are empty or
// zero UUIDs.
//
// Example:
//
//	target := UserTarget(userID)
//	fmt.Println(target.Kind, target.URI) // "resource tack:user/<userID>"
func UserTarget(userID uuid.UUID) Target {
	return Target{
		Kind:         TargetKindResource,
		NodeType:     "",
		Reference:    "",
		Name:         "",
		URI:          userTargetPrefix + userID.String(),
		RelationType: "",
		ID:           userID,
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,
		OwnerID:      uuid.Nil,
	}
}

// TokenTarget returns a resource audit target for tokenID.
//
// The target uses tokenID as its ID and label as its name. Its URI
// appends the string form of tokenID to [APIAccessURIPrefix].
//
// Example:
//
//	target := TokenTarget(tokenID, "ci")
//	fmt.Println(target.Name, target.URI) // "ci tack:api_token/<tokenID>"
func TokenTarget(tokenID uuid.UUID, label string) Target {
	return Target{
		Kind:         TargetKindResource,
		NodeType:     "",
		Reference:    "",
		Name:         label,
		URI:          APIAccessURIPrefix + tokenID.String(),
		RelationType: "",
		ID:           tokenID,
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,
		OwnerID:      uuid.Nil,
	}
}

// MemberTarget returns a relationship audit target from orgID to userID.
//
// The target uses memberID as the membership row ID. Failure events can
// use [uuid.Nil] for memberID when the row does not exist. The target
// uses memberRelation as its relationship type.
//
// Example:
//
//	target := MemberTarget(memberID, orgID, userID)
//	fmt.Println(target.Kind, target.RelationType) // "relationship org_member"
func MemberTarget(memberID, orgID, userID uuid.UUID) Target {
	return Target{
		Kind:         TargetKindRelationship,
		NodeType:     "",
		Reference:    "",
		Name:         "",
		URI:          "",
		RelationType: memberRelation,
		ID:           memberID,
		SourceID:     orgID,
		TargetID:     userID,
		OwnerID:      uuid.Nil,
	}
}
