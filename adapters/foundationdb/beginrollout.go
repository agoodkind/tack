package foundationdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// Begin starts one candidate version for a stable authority.
//
// In one transaction it records both write versions, the permission event
// boundary, and the backfill phase, and schedules the rollout work item.
//
//   - A stable authority can start one candidate.
func (s *SearchAccessRolloutStore) Begin(
	ctx context.Context,
	request searchdomain.BeginAccessRollout,
) (searchdomain.AccessRollout, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rollout.begin")(&operationErr)
	rollout, operationErr := s.begin(ctx, request)

	return rollout, operationErr
}

// scheduleRolloutWork writes the rollout work item of authorityID at
// generation.
func scheduleRolloutWork(
	ctx context.Context,
	transaction fdb.Transaction,
	work *SearchWorkStore,
	authorityID uuid.UUID,
	generation int64,
) error {
	class := searchdomain.WorkClassRollout
	existing, found, err := readSearchWork(ctx, transaction, class, authorityID, uuid.Nil)
	if err != nil {
		return err
	}

	var previous *searchWorkRecord
	if found {
		previous = &existing
	}

	record := searchWorkRecord{
		OrgID:      authorityID,
		NodeID:     uuid.Nil,
		Generation: generation,
		Revision:   0,
		Deleted:    false,
		EnqueuedAt: work.clock.Now().UTC(),
	}

	return writeSearchWork(ctx, transaction, class, record, previous)
}

func (s *SearchAccessRolloutStore) begin(
	ctx context.Context,
	request searchdomain.BeginAccessRollout,
) (searchdomain.AccessRollout, error) {
	var rollout searchdomain.AccessRollout
	var err error
	if request.AuthorityID == uuid.Nil || !s.policies.Supports(request.CandidateVersion) {
		invalid := fmt.Errorf(
			"candidate version %q %w",
			request.CandidateVersion,
			errIsNotARegisteredPolicyOrTheAuthorityIsEmpty,
		)

		return rollout, searchStorageError(
			ctx,
			"search.rollout.begin_invalid",
			"begin access rollout",
			uuid.Nil,
			invalid,
		)
	}

	var begun searchRolloutRecord
	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			record, readErr := readRollout(ctx, transaction, request.AuthorityID)
			if readErr != nil {
				return readErr
			}

			if record.Phase != string(searchdomain.AccessStable) ||
				record.Generation != request.ExpectedGeneration ||
				record.ActiveVersion == request.CandidateVersion {
				return searchdomain.ErrRolloutInProgress
			}

			generation, counterErr := incrementSearchCounter(
				ctx,
				transaction,
				searchRolloutGenerationKey(request.AuthorityID),
			)
			if counterErr != nil {
				return counterErr
			}

			event, eventErr := readPermissionEvent(ctx, transaction, request.AuthorityID)
			if eventErr != nil {
				return eventErr
			}

			versions := []string{record.ActiveVersion, request.CandidateVersion}
			slices.Sort(versions)
			begun = record
			begun.CandidateVersion, begun.WriteVersions = request.CandidateVersion, versions
			begun.Phase, begun.ScanCursor, begun.VerifyCursor, begun.RetireCursor = string(
				searchdomain.AccessBackfill,
			), "", "", ""
			begun.ScanComplete, begun.AffectedPass = false, false
			begun.Generation, begun.PermissionEventVersion = generation, event
			begun.InitiatedOperationID, begun.InitiatedActorID = request.Initiation.OperationID, request.Initiation.ActorID
			begun.InitiatedOperation = request.Initiation.Operation
			if writeErr := writeSearchRecord(
				ctx,
				transaction,
				searchRolloutKey(request.AuthorityID),
				begun,
			); writeErr != nil {
				return writeErr
			}

			return scheduleRolloutWork(ctx, transaction, s.work, request.AuthorityID, generation)
		},
	)
	if errors.Is(err, searchdomain.ErrRolloutInProgress) {
		return rollout, err
	}

	if err != nil {
		return rollout, searchStorageError(
			ctx,
			"search.rollout.begin_failed",
			"begin access rollout of authority "+request.AuthorityID.String(),
			uuid.Nil,
			err,
		)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.rollout.begun",
		slog.String("policy_scope_fingerprint", logFingerprint(request.AuthorityID)),
		slog.String("candidate_version", request.CandidateVersion),
		slog.Int64("generation", begun.Generation),
	)

	return begun.rollout(), nil
}
