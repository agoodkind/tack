package audit

// hasPII reports whether an actor includes nonempty personal data for
// audit.pii.
func hasPII(a Actor) bool {
	return a.Email != "" || a.Name != "" || a.IP != "" || a.UserAgent != "" || a.APITokenLabel != ""
}

const (
	actorKindUnknown         int16 = 0
	actorKindUser            int16 = 1
	actorKindService         int16 = 2
	actorKindSystem          int16 = 3
	actorKindToken           int16 = 4
	actorKindOperator        int16 = 5
	actorKindUnauthenticated int16 = 6
)

// ActorKindCode returns the ledger code for an actor type.
//
// The reader uses zero for an unknown type.
//
// Example:
//
//	1
func ActorKindCode(t ActorType) int16 {
	switch t {
	case ActorUser:
		return actorKindUser
	case ActorService:
		return actorKindService
	case ActorSystem:
		return actorKindSystem
	case ActorToken:
		return actorKindToken
	case ActorOperator:
		return actorKindOperator
	case ActorUnauthenticated:
		return actorKindUnauthenticated
	default:
		return actorKindUnknown
	}
}
