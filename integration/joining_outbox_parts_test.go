package integration

import (
	"encoding/json"

	"goodkind.io/tack/core/audit"
)

// decodeOutboxEvent appends part payloads to envelopes and decodes their
// complete event when it reads the manifest.
func decodeOutboxEvent(entry []byte, envelopes map[string][]byte) (audit.Event, bool) {
	var record struct {
		Message string `json:"audit_message"`
		EventID string `json:"event_id"`
		Payload []byte `json:"payload"`
	}
	var event audit.Event
	if json.Unmarshal(entry, &record) != nil {
		return event, false
	}

	switch record.Message {
	case "":
		return event, json.Unmarshal(entry, &event) == nil
	case "event_part":
		envelopes[record.EventID] = append(envelopes[record.EventID], record.Payload...)

		return event, false
	default:
		var envelope struct {
			Event audit.Event `json:"event"`
		}
		decoded := json.Unmarshal(envelopes[record.EventID], &envelope) == nil
		delete(envelopes, record.EventID)

		return envelope.Event, decoded
	}
}
