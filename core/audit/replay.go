package audit

import (
	"encoding/json"
)

// ReplayPartitionKey derives the broker key for a replay.
//
// Invalid JSON produces a nil key.
//
// Example:
//
//	{"verb":"node.read"}
func ReplayPartitionKey(payload []byte) []byte {
	var ev Event
	if err := json.Unmarshal(payload, &ev); err != nil {
		return nil
	}

	return PartitionKey(ev)
}
