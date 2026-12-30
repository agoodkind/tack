package foundationdb

import (
	"context"
	"encoding/base64"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// CompleteVerify checks one batch against the exact write versions and each
// node's recorded access generation.
//
// A stale page keeps the cursor and schedules repair unless page work is
// pending. Before activation, the last batch of the full pass starts the
// affected pass. During retirement, the last batch compares the permission
// event boundary and repeats verification or completes the rollout. In the
// affected pass, it calls completeAffected and logs progress.
//
//   - A changed node can require another verification pass.
func (s *SearchAccessRolloutStore) CompleteVerify(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.AccessRollout,
	documents []searchdomain.RolloutDocument,
	states map[string]searchdomain.DocumentAccess,
	done bool,
) (searchdomain.RolloutStep, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rollout.complete_verify")(&operationErr)
	step, operationErr := s.completeVerify(ctx, work, read, documents, states, done)

	return step, operationErr
}

// completedRollout returns the stable state after a finished retirement.
func completedRollout(record searchRolloutRecord) searchRolloutRecord {
	record.CandidateVersion, record.PreviousVersion = "", ""
	record.WriteVersions = []string{record.ActiveVersion}
	record.Phase = string(searchdomain.AccessStable)
	record.ScanCursor, record.VerifyCursor, record.RetireCursor, record.ScanComplete = "", "", "", false
	record.AffectedPass = false

	return record
}

func logRolloutVerification(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.AccessRollout,
	progress affectedProgress,
	count int,
	step searchdomain.RolloutStep,
) {
	if progress.ran {
		telemetry.L(ctx).InfoContext(
			ctx,
			"search.rollout.affected_progress",
			slog.String("policy_scope_fingerprint", logFingerprint(work.OrgID)),
			slog.Int64("generation", read.Generation),
			slog.Int("remaining_nodes", progress.remaining),
			slog.Bool("remaining_at_least", progress.capped),
		)
	}

	telemetry.L(ctx).DebugContext(
		ctx,
		"search.rollout.verified",
		slog.String("policy_scope_fingerprint", logFingerprint(work.OrgID)),
		slog.Int("documents", count),
		slog.Int("step", int(step)),
	)
}

func (s *SearchAccessRolloutStore) completeVerify(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.AccessRollout,
	documents []searchdomain.RolloutDocument,
	states map[string]searchdomain.DocumentAccess,
	done bool,
) (searchdomain.RolloutStep, error) {
	var step searchdomain.RolloutStep
	var err error
	step = searchdomain.RolloutContinue
	var progress affectedProgress
	err = s.rolloutStep(
		ctx,
		work,
		read,
		func(transaction fdb.Transaction, record *searchRolloutRecord, workRecord searchWorkRecord) error {
			if record.AffectedPass {
				var affectedErr error
				step, progress, affectedErr = completeAffected(
					ctx,
					transaction,
					work,
					record,
					documents,
					states,
					s.work.clock.Now(),
				)

				return affectedErr
			}

			stale, staleErr := staleRolloutNodes(
				ctx,
				transaction,
				work.OrgID,
				documents,
				states,
				record.WriteVersions,
			)
			if staleErr != nil {
				return staleErr
			}

			if len(stale) > 0 {
				step = searchdomain.RolloutWait

				return scheduleRolloutRepairs(
					ctx,
					transaction,
					s.work.clock.Now(),
					work.OrgID,
					stale,
				)
			}

			if !done {
				record.VerifyCursor = rolloutCursor(work.OrgID, documents)

				return nil
			}

			if record.Phase == string(searchdomain.AccessVerifying) {
				record.AffectedPass, record.VerifyCursor = true, ""

				return nil
			}

			event, eventErr := readPermissionEvent(ctx, transaction, work.OrgID)
			if eventErr != nil {
				return eventErr
			}

			if event != record.PermissionEventVersion {
				record.PermissionEventVersion, record.VerifyCursor = event, ""

				return nil
			}

			*record = completedRollout(*record)
			clearSearchWork(transaction, work, workRecord)
			step = searchdomain.RolloutComplete

			return nil
		},
	)
	if err != nil {
		return step, searchStorageError(
			ctx,
			"search.rollout.verify_failed",
			"checkpoint access verification of authority "+work.OrgID.String(),
			uuid.Nil,
			err,
		)
	}

	logRolloutVerification(ctx, work, read, progress, len(documents), step)

	return step, nil
}

func rolloutCursor(orgID uuid.UUID, documents []searchdomain.RolloutDocument) string {
	last := documents[len(documents)-1]
	key := searchIssuedKey(
		orgID,
		last.NodeID,
		last.Document.Revision,
		last.Document.Ordinal,
		last.Document.Projection,
	)

	return base64.RawURLEncoding.EncodeToString(key)
}
