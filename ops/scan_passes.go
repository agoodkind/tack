package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/node"
)

func (s *strictScan) runPasses(
	ctx context.Context,
	report StrictValidationReport,
	execute bool,
	reportLimit int,
) (StrictValidationReport, error) {
	var err error
	var change node.StrictEvidenceChange

	for report.Passes = 1; report.Passes <= maxStrictPasses; report.Passes++ {
		if err := s.pass(ctx, change, report.Passes == 1); err != nil {
			return report, err
		}

		change, err = s.recapture(ctx)
		if err != nil {
			return report, err
		}

		if !change.Empty() {
			continue
		}

		report.RecordsValidated = len(s.validated)
		s.fill(&report, reportLimit)
		if !execute {
			return report, nil
		}

		if report.ViolationCount > 0 {
			return report, strictFailure(
				ctx,
				"refuse strict validation activation",
				fmt.Errorf("%d invalid records: %w", report.ViolationCount, errStrictViolations),
			)
		}

		activation := node.StrictActivation{
			Active:           true,
			ActivatedAt:      clock.Now().UTC(),
			ScanID:           report.ScanID,
			RecordsValidated: report.RecordsValidated,
		}
		_, err = s.store.ActivateStrict(ctx, s.evidence, activation)
		if errors.Is(err, node.ErrStrictEvidenceChanged) {
			change, err = s.recapture(ctx)
			if err != nil {
				return report, err
			}

			continue
		}

		if err != nil {
			return report, strictFailure(ctx, "activate strict validation", err)
		}

		report.Activated = true

		return report, nil
	}

	return report, strictFailure(
		ctx,
		"complete the strict validation scan",
		fmt.Errorf(
			"evidence changed in each of %d passes: %w",
			maxStrictPasses,
			node.ErrStrictEvidenceChanged,
		),
	)
}

func (s *strictScan) recapture(ctx context.Context) (node.StrictEvidenceChange, error) {
	later, err := s.store.CaptureStrictEvidence(ctx)
	if err != nil {
		return node.StrictEvidenceChange{
			Buckets:       nil,
			Organizations: nil,
		}, strictFailure(ctx, "capture the strict validation evidence", err)
	}

	change := s.evidence.Compare(later)
	s.evidence = later

	for _, orgID := range change.Organizations {
		delete(s.cache, orgID)
	}

	return change, nil
}

func (s *strictScan) fill(report *StrictValidationReport, reportLimit int) {
	report.ViolationCount = len(s.violations)

	all := make([]StrictViolation, 0, len(s.violations))
	for _, violation := range s.violations {
		all = append(all, violation)
	}

	slices.SortFunc(all, compareStrictViolation)
	report.FirstViolations = all[:min(len(all), reportLimit)]
}

// checkReportedViolations rejects a --max-violations value outside 1 through
// maxReportedViolations.
func checkReportedViolations(ctx context.Context, reportLimit int) error {
	if reportLimit >= 1 && reportLimit <= maxReportedViolations {
		return nil
	}

	err := &opsError{
		message: fmt.Sprintf(
			"--max-violations is %d and must be from 1 through %d",
			reportLimit,
			maxReportedViolations,
		),
	}

	return strictFailure(ctx, "check the strict validation report limit", err)
}

func strictFailure(ctx context.Context, operation string, err error) error {
	slog.ErrorContext(
		ctx,
		"strict.validation_failed",
		slog.String("operation", operation),
		slog.String("err", err.Error()),
	)

	return fmt.Errorf("%s: %w", operation, err)
}
