package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
)

// decodeEventEnvelope decodes one event envelope and rejects unknown JSON
// fields. It requires the payload to end after the envelope, allowing
// trailing whitespace.
func decodeEventEnvelope(payload []byte) (eventEnvelope, error) {
	var envelope eventEnvelope
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return eventEnvelope{}, validationError("decode envelope: " + err.Error())
	}

	if !decoderAtEnd(decoder) {
		return eventEnvelope{}, errUnexpectedDataAfterTheEventEnvelope
	}

	return envelope, nil
}

// decoderAtEnd attempts to decode one more JSON value and returns true only
// when that decode returns [io.EOF].
func decoderAtEnd(decoder *json.Decoder) bool {
	var trailing json.RawMessage

	return errors.Is(decoder.Decode(&trailing), io.EOF)
}

// Records returns outbox records in publication order.
//
// When Multipart returns false, it returns plain event JSON as one record.
// Otherwise, it returns ordered part messages followed by the manifest
// message.
//
//	part 1 -> part 2 -> header
func (e EncodedEvent) Records() ([][]byte, error) {
	header, parts, err := e.HeaderAndParts()
	if err != nil {
		return nil, err
	}

	return append(parts, header), nil
}

// FitsSingleRecord reports whether eventJSON fits in one plain outbox
// record at or below the EventPartMaxBytes size limit.
//
// The byte limit includes an event exactly at the boundary.
//
//	true
func FitsSingleRecord(eventJSON []byte) bool {
	return len(eventJSON) <= EventPartMaxBytes
}

// DecodeTransportMessage detects transport messages and rejects unknown
// fields during decoding.
//
// It returns false without an error if the probe fails or audit_message is
// empty. It requires a supported version and kind, a nonzero event ID and
// part count, and a valid transport digest.
//
//	{"unexpected":true}
func DecodeTransportMessage(raw []byte) (transportMessage, bool, error) {
	var message transportMessage
	var probe messageProbe
	probeErr := json.Unmarshal(raw, &probe)
	isTransport := probeErr == nil && probe.Message != ""
	if !isTransport {
		return message, false, nil
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&message); err != nil {
		return transportMessage{}, true, validationError(
			"decode audit transport message: " + err.Error(),
		)
	}

	if message.FormatVersion != eventPartsFormatVersion {
		return transportMessage{}, true, validationError(
			fmt.Sprintf(
				"audit transport message %s uses unsupported format version %d",
				message.EventID,
				message.FormatVersion,
			),
		)
	}

	if message.Message != messageKindPart && message.Message != messageKindManifest {
		return transportMessage{}, true, validationError(
			fmt.Sprintf(
				"audit transport message %s has unsupported kind %q",
				message.EventID,
				message.Message,
			),
		)
	}

	if message.EventID == uuid.Nil || message.PartCount == 0 ||
		!isSHA256Hex(message.TransportDigest) {
		return transportMessage{}, true, validationError(
			fmt.Sprintf(
				"audit transport message %s has an invalid event ID, part count, or transport digest",
				message.EventID,
			),
		)
	}

	return message, true, nil
}

// decodeManifestHeader decodes and validates Header as a manifest message.
func decodeManifestHeader(header []byte) (transportMessage, error) {
	message, isTransport, err := DecodeTransportMessage(header)
	if err != nil {
		return transportMessage{}, err
	}

	if !isTransport || message.Message != messageKindManifest {
		return transportMessage{}, errAuditEventHeaderIsNotAManifestMessage
	}

	return message, nil
}
