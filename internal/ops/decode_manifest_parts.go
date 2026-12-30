package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/clispec"
)

// parseAuditManifestUUID parses a flag value as a UUID. Its error
// identifies the flag and omits the value.
func parseAuditManifestUUID(ctx context.Context, flag, value string) (uuid.UUID, error) {
	identifier, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.manifest_parts_bad_flag",
			slog.String("flag", flag),
			slog.String("err", "the value is not a UUID"),
		)

		return uuid.Nil, &opsError{
			message: fmt.Sprintf("%s: %s must be a UUID", auditManifestPartsCommand, flag),
		}
	}

	return identifier, nil
}

// decodeAuditManifestInput decodes the encoded command input.
func decodeAuditManifestInput(raw json.RawMessage) (auditManifestPartsInput, error) {
	input := auditManifestPartsInput{
		InputMarker:    clispec.InputMarker{},
		Org:            "",
		EventID:        "",
		VerifyPayloads: false,
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		slog.Error("audit.manifest_parts_input_failed", slog.String("err", err.Error()))

		return input, fmt.Errorf("%s: decode the command input: %w", auditManifestPartsCommand, err)
	}

	return input, nil
}

// auditManifestPartsSafeInput returns canonical UUID flag values for the
// audit event. It returns an empty string for each malformed value.
func auditManifestPartsSafeInput(raw json.RawMessage) (json.RawMessage, error) {
	input, err := decodeAuditManifestInput(raw)
	if err != nil {
		return nil, err
	}

	safe, err := json.Marshal(auditManifestPartsInput{
		InputMarker:    clispec.InputMarker{},
		Org:            audit.CanonicalUUID(input.Org),
		EventID:        audit.CanonicalUUID(input.EventID),
		VerifyPayloads: input.VerifyPayloads,
	})
	if err != nil {
		slog.Error("audit.manifest_parts_input_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("%s: encode the safe input: %w", auditManifestPartsCommand, err)
	}

	return safe, nil
}

// auditManifestPartsSpec declares an audited read with a target function
// and a safe input function that stores only parsed UUID flag values.
func auditManifestPartsSpec() audit.Spec {
	return audit.Spec{
		Verb:      string(audit.VerbAuditRead),
		Reads:     true,
		Class:     audit.OperationRead,
		Targets:   auditManifestPartsTargets,
		SafeInput: auditManifestPartsSafeInput,

		Mutates:                    false,
		Atomic:                     false,
		CreatesAuditInfrastructure: false,
	}
}

// auditManifestPartsTargets returns the audited event target. It returns
// the fixed target when the event ID does not parse.
func auditManifestPartsTargets(_ context.Context, raw json.RawMessage) ([]audit.Target, error) {
	input, err := decodeAuditManifestInput(raw)
	if err != nil {
		return nil, err
	}

	return []audit.Target{
		audit.ResourceTarget(audit.ResourceURI(audit.EventURIPrefix, input.EventID)),
	}, nil
}
