package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/google/uuid"
)

// ManifestDeclaration contains bounded metadata from the selected event.
type ManifestDeclaration struct {
	Raw     []byte
	Format  string
	Class   string
	Phase   string
	Outcome string
}

// ReadEvidence checks the manifest declaration for one event.
//
// It checks the audit format and rejects missing or invalid evidence.
//
// Example:
//
//	ManifestDeclaration{Format: "2"}
func (d ManifestDeclaration) ReadEvidence(eventID uuid.UUID) (*ReadEvidence, error) {
	if len(d.Raw) > EventPartMaxBytes {
		return nil, validationError(
			fmt.Sprintf("event %s declares oversized read evidence", eventID),
		)
	}

	format, err := strconv.ParseUint(d.Format, 10, 16)
	if err != nil ||
		(format != uint64(AuditFormatLegacy) && format != uint64(AuditFormatComplete)) {
		return nil, validationError(
			fmt.Sprintf("event %s declares an invalid audit format", eventID),
		)
	}

	var read *ReadEvidence
	if d.Raw != nil {
		decoder := json.NewDecoder(bytes.NewReader(d.Raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&read); err != nil || read == nil || !decoderAtEnd(decoder) {
			return nil, validationError(
				fmt.Sprintf("event %s does not declare valid read evidence", eventID),
			)
		}
	}

	if format == uint64(AuditFormatComplete) {
		var event Event
		event.Context.OperationClass = OperationClass(d.Class)
		event.Context.Phase = Phase(d.Phase)
		event.Context.Read = read
		event.Outcome = Outcome(d.Outcome)
		if validatePhase(event.Context.OperationClass, event.Context.Phase, event.Outcome) != nil {
			return nil, validationError(
				fmt.Sprintf("event %s declares invalid read evidence", eventID),
			)
		}

		if (event.Context.OperationClass == OperationRead || read != nil) &&
			validateClassEvidence(event) != nil {
			return nil, validationError(
				fmt.Sprintf("event %s declares invalid read evidence", eventID),
			)
		}
	} else if read != nil {
		return nil, validationError(
			fmt.Sprintf("event %s declares invalid read evidence for its audit format", eventID),
		)
	}

	if read == nil {
		return nil, validationError(
			fmt.Sprintf(
				"event %s did not record read evidence; manifest verification is unavailable",
				eventID,
			),
		)
	}

	if read.Count == 0 && read.ManifestParts == 0 && read.ManifestSHA256 == "" {
		return nil, validationError(
			fmt.Sprintf(
				"event %s did not record a manifest declaration; manifest verification is unavailable",
				eventID,
			),
		)
	}

	return read, nil
}
