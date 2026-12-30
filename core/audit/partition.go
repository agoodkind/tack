package audit

import (
	"encoding/json"
	"fmt"
	"log/slog"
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
	shard := int(ShardOf(ev.Actor.ID, ev.EventID))
	out := make([]byte, 0, 18)
	out = append(out, ev.Context.OrgID[:]...)
	out = append(out, byte((shard>>8)&0xFF), byte(shard&0xFF))

	return out
}
