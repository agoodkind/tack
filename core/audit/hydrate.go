package audit

// exportEvent copies the row's org column into the event hash input while
// rowHashInputFor separately encodes the original context JSON. Verification
// must detect changes to either org representation.
func exportEvent(row Row) Event {
	context := row.Context
	context.OrgID = row.OrgID

	return Event{
		Verb:    row.Action,
		EventID: row.EventID,
		Actor: Actor{
			Type:          actorTypeFromCode(row.ActorKind),
			ID:            row.ActorID,
			Email:         "",
			Name:          "",
			SessionID:     "",
			IP:            "",
			UserAgent:     "",
			RequestID:     "",
			APITokenLabel: "",
		},
		Entity: Entity{
			Type:       row.EntityKind,
			NodeType:   "",
			ID:         row.EntityID,
			Identifier: "",
			Name:       "",
		},
		Context:        context,
		Delta:          row.Delta,
		Outcome:        row.Outcome,
		Error:          row.Error,
		IdempotencyKey: row.IdempotencyKey,
		OccurredAt:     row.EventTime,
		Extra:          row.Extra,
	}
}

const hashMismatch = "hash mismatch"

func actorTypeFromCode(code int16) ActorType {
	switch code {
	case actorKindUser:
		return ActorUser
	case actorKindService:
		return ActorService
	case actorKindSystem:
		return ActorSystem
	case actorKindToken:
		return ActorToken
	case actorKindOperator:
		return ActorOperator
	case actorKindUnauthenticated:
		return ActorUnauthenticated
	default:
		return ""
	}
}

func bytesEqual(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}

	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}

	return true
}
