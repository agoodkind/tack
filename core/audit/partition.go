package audit

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// MarshalEvent encodes an event as JSON.
//
// Encoding does not record the event.
//
// Example input:
//
//	Event{Verb: "node.read"}
func MarshalEvent(ev Event) ([]byte, error) {
	out, err := json.Marshal(ev)
	if err != nil {
		slog.Error(
			"audit.kafka.marshal_failed",
			slog.String("verb", ev.Verb),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("audit kafka marshal: %w", err)
	}

	return out, nil
}

// PartitionKey returns the broker key for an event.
//
// The key starts with the organization ID and ends with the two shard bytes
// in big-endian order.
//
// Example key in hexadecimal:
//
//	000000000000000000000000000000000001
func PartitionKey(ev Event) []byte {
	return brokerKey(ev.Context.OrgID, ShardOf(ev.Actor.ID, ev.EventID))
}

func brokerKey(orgID uuid.UUID, shard int16) []byte {
	const shardBytes = 2
	const byteBits = 8
	const byteMask = 0xff
	key := make([]byte, 0, len(orgID)+shardBytes)
	key = append(key, orgID[:]...)

	return append(key, byte((shard>>byteBits)&byteMask), byte(shard&byteMask))
}
