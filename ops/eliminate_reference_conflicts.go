package ops

import (
	"context"
	"fmt"
	"log/slog"
)

// RepairReferenceUniqueness seeds counters, renumbers duplicates, and
// writes reference keys.
//
// It does not change state unless opts.Execute is true.
//
//	{"Execute": false}
func RepairReferenceUniqueness(
	ctx context.Context,
	env *Env,
	opts RepairReferenceOptions,
) (RepairReferenceReport, error) {
	if opts.Keep == "" {
		opts.Keep = keepOldest
	}

	if opts.Keep != keepOldest && opts.Keep != keepNewest {
		return RepairReferenceReport{}, &opsError{
			message: fmt.Sprintf(
				"keep policy %q: want %q or %q",
				opts.Keep,
				keepOldest,
				keepNewest,
			),
		}
	}

	report := RepairReferenceReport{
		Renumbered: nil,
		Counters:   nil,
		Keys:       nil,
	}
	orgIDs, err := listOrgIDs(ctx, env)
	if err != nil {
		return report, err
	}

	// Each stage returns committed changes even on failure. Add them to the
	// report before returning the error. The caller must record every change
	// that FoundationDB committed before a partial failure (TACK-452).
	for orgID := range orgIDs {
		seeded, seedErr := seedReferenceCounters(ctx, env, orgID, opts.Execute)
		report.Counters = append(report.Counters, seeded...)
		if seedErr != nil {
			return report, seedErr
		}
	}

	duplicates, err := FindDuplicateReferences(ctx, env)
	if err != nil {
		return report, err
	}

	applied := 0
	beforeRename := func() error {
		if opts.FailAfterRenames > 0 && applied >= opts.FailAfterRenames {
			faultErr := fmt.Errorf("%w after %d rename(s)", ErrRepairFaultInjected, applied)
			env.Log.WarnContext(
				ctx,
				"repair.reference_uniqueness.fault_injected",
				slog.Int("applied_renames", applied),
				slog.String("err", faultErr.Error()),
			)

			return faultErr
		}

		applied++

		return nil
	}

	for _, duplicate := range duplicates {
		renamed, renameErr := renumberDuplicateGroup(ctx, env, duplicate, opts, beforeRename)
		report.Renumbered = append(report.Renumbered, renamed...)
		if renameErr != nil {
			return report, renameErr
		}
	}

	if !opts.Execute {
		return report, nil
	}

	for orgID := range orgIDs {
		written, writeErr := writeAllReferenceKeys(ctx, env, orgID)
		report.Keys = append(report.Keys, written...)
		if writeErr != nil {
			return report, writeErr
		}
	}

	return report, nil
}
