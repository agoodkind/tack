package audit

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

const (
	// eventPartsFormatVersion sets the supported part and manifest format to 1.
	eventPartsFormatVersion uint16 = 1
	// messageKindPart identifies an event part with the audit_message value
	// event_part.
	messageKindPart = "event_part"
	// messageKindManifest identifies a manifest with the audit_message value
	// event_manifest.
	messageKindManifest = "event_manifest"
)

// transportMessage contains the JSON fields for a part or manifest message.
type transportMessage struct {
	Message         string    `json:"audit_message"`
	FormatVersion   uint16    `json:"format_version"`
	EventID         uuid.UUID `json:"event_id"`
	OrgID           uuid.UUID `json:"org_id"`
	Shard           int16     `json:"shard"`
	PartCount       uint32    `json:"part_count"`
	TransportDigest string    `json:"transport_digest"`
	PartIndex       uint32    `json:"part_index,omitzero"`
	PartDigest      string    `json:"part_digest,omitempty"`
	Payload         []byte    `json:"payload,omitempty"`
	CommitVersion   string    `json:"commit_version,omitempty"`
}

// messageProbe contains only audit_message for the initial transport check.
type messageProbe struct {
	Message string `json:"audit_message"`
}

// newManifestMessage creates a manifest with the event ID, organization ID,
// shard, part count, and transport digest.
func newManifestMessage(event Event, count uint32, transportDigest string) transportMessage {
	return transportMessage{
		Message:         messageKindManifest,
		FormatVersion:   eventPartsFormatVersion,
		EventID:         event.EventID,
		OrgID:           event.Context.OrgID,
		Shard:           ShardOf(event.Actor.ID, event.EventID),
		PartCount:       count,
		TransportDigest: transportDigest,
		PartIndex:       0,
		PartDigest:      "",
		Payload:         nil,
		CommitVersion:   "",
	}
}

// encodeTransportMessage marshals a transport message to JSON and reports
// encoding errors with the event ID.
func encodeTransportMessage(message transportMessage) ([]byte, error) {
	encoded, err := json.Marshal(message)
	if err != nil {
		slog.Error(
			"audit.event_parts.message_encode_failed",
			slog.String("event_id", message.EventID.String()),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf(
			"encode audit transport message for event %s: %w",
			message.EventID,
			err,
		)
	}

	return encoded, nil
}

// Messages returns JSON part messages in Parts order, followed by Header.
//
// The relay publishes the messages in that order.
//
//	part 1 -> part 2 -> header
func (e EncodedEvent) Messages() ([][]byte, error) {
	messages, err := e.partMessages()
	if err != nil {
		return nil, err
	}

	return append(messages, e.Header), nil
}

// partMessages encodes each part as a JSON transport message in Parts order.
func (e EncodedEvent) partMessages() ([][]byte, error) {
	manifest, err := decodeManifestHeader(e.Header)
	if err != nil {
		return nil, err
	}

	messages := make([][]byte, 0, len(e.Parts)+1)
	for _, part := range e.Parts {
		message := manifest
		message.Message = messageKindPart
		message.PartIndex, message.PartDigest, message.Payload = part.Index, part.Digest, part.Payload
		encoded, err := encodeTransportMessage(message)
		if err != nil {
			return nil, err
		}

		messages = append(messages, encoded)
	}

	return messages, nil
}

// HeaderAndParts returns the outbox header record and ordered part records.
//
// For a multipart event, it returns the manifest as the header and the part
// messages. For a single-record event, it returns plain event JSON as the
// header and an empty part list.
//
//	header, [part 1, part 2]
func (e EncodedEvent) HeaderAndParts() ([]byte, [][]byte, error) {
	if e.Multipart() {
		parts, err := e.partMessages()

		return e.Header, parts, err
	}

	if len(e.Parts) != 1 {
		return nil, nil, validationError(
			fmt.Sprintf("audit event %s: a single record requires exactly one part", e.EventID),
		)
	}

	envelope, err := decodeEventEnvelope(e.Parts[0].Payload)
	if err != nil {
		return nil, nil, validationError(fmt.Sprintf("audit event %s: %s", e.EventID, err.Error()))
	}

	eventJSON, err := MarshalEvent(envelope.Event)

	return eventJSON, [][]byte{}, err
}
