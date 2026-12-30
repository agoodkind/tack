package ops

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

const (
	strictScanPageSize = 100
	// maxStrictPasses limits rescans when the scan evidence changes.
	maxStrictPasses = 5
	// defaultReportedViolations is the number of invalid records the report
	// lists when the operator does not pass --max-violations.
	defaultReportedViolations = 20
	// maxReportedViolations is the largest --max-violations value. It limits
	// the size of the printed report.
	maxReportedViolations = 5000
)

var errStrictViolations = errors.New("the strict validation scan found invalid node records")

// StrictValidationStore reads write fence evidence and node records and
// writes the activation record.
type StrictValidationStore interface {
	StrictActivation(ctx context.Context) (node.StrictActivation, error)
	CaptureStrictEvidence(ctx context.Context) (node.StrictEvidence, error)
	StrictScanPage(
		ctx context.Context,
		cursor string,
		limit int,
	) ([]node.StrictRecord, string, error)
	ActivateStrict(
		ctx context.Context,
		evidence node.StrictEvidence,
		activation node.StrictActivation,
	) (node.StrictEvidenceChange, error)
}

// StrictViolation identifies a node record that its organization's schema
// rejects.
type StrictViolation struct {
	OrgID    uuid.UUID `json:"org_id"`
	NodeID   uuid.UUID `json:"node_id"`
	NodeType string    `json:"node_type"`
	Reason   string    `json:"reason"`
}

// StrictValidationReport is the result of one strict validation run.
type StrictValidationReport struct {
	AlreadyActive    bool              `json:"already_active"`
	Activated        bool              `json:"activated"`
	ScanID           uuid.UUID         `json:"scan_id"`
	RecordsValidated int               `json:"records_validated"`
	Passes           int               `json:"passes"`
	ViolationCount   int               `json:"violation_count"`
	FirstViolations  []StrictViolation `json:"first_violations"`
}

type strictScan struct {
	store        StrictValidationStore
	schemas      storeSchemaSource
	evidence     node.StrictEvidence
	violations   map[uuid.UUID]StrictViolation
	cache        map[uuid.UUID]node.Schema
	validated    map[uuid.UUID]uuid.UUID
	dependencies map[uuid.UUID][]uuid.UUID
}

// RunStrictValidation captures evidence and validates every stored node
// record.
//
// When the evidence changes, it repeats validation for the affected buckets
// and organizations until the evidence stops changing. When execute is
// false, it returns the report without an error, including the invalid
// records. When execute is true, it returns an error while any record is
// invalid and does not activate strict validation. Otherwise, it activates
// strict validation in one transaction that compares the evidence again.
// The report counts every invalid record and lists at most reportLimit of
// them, ordered by organization ID and then node ID.
//
//	StrictValidationReport{}
func RunStrictValidation(
	ctx context.Context,
	store StrictValidationStore,
	schemas storeSchemaSource,
	execute bool,
	reportLimit int,
) (StrictValidationReport, error) {
	var report StrictValidationReport
	current, err := store.StrictActivation(ctx)
	if err != nil {
		return report, strictFailure(ctx, "read the strict validation activation record", err)
	}

	if current.Active {
		report.AlreadyActive, report.ScanID, report.RecordsValidated = true, current.ScanID, current.RecordsValidated

		return report, nil
	}

	report.ScanID, err = uuid.NewV7()
	if err != nil {
		return report, strictFailure(ctx, "create the strict validation scan ID", err)
	}

	evidence, err := store.CaptureStrictEvidence(ctx)
	if err != nil {
		return report, strictFailure(ctx, "capture the strict validation evidence", err)
	}

	scan := &strictScan{
		store:        store,
		schemas:      schemas,
		evidence:     evidence,
		violations:   map[uuid.UUID]StrictViolation{},
		cache:        map[uuid.UUID]node.Schema{},
		validated:    map[uuid.UUID]uuid.UUID{},
		dependencies: map[uuid.UUID][]uuid.UUID{},
	}

	return scan.runPasses(ctx, report, execute, reportLimit)
}
