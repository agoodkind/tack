package foundationdb

import (
	"context"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// CompleteScan schedules access work for one bounded page of the
// authority's nodes and checkpoints the backfill or retirement scan in the
// same transaction.
//
// The final page starts verification.
//
//   - A page of 3 nodes can schedule 3 access updates.
func (s *SearchAccessRolloutStore) CompleteScan(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.AccessRollout,
	scan searchdomain.ScanResult,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rollout.complete_scan")(&operationErr)
	operationErr = s.completeScan(ctx, work, read, scan)

	return operationErr
}

// BeginRetire starts removing the previous version after activation.
//
// The same transaction rereads the previous version's session presence. A
// session that opened under that version after the worker's check blocks
// retirement.
//
//   - The previous version can leave the write set.
func (s *SearchAccessRolloutStore) BeginRetire(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.AccessRollout,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rollout.begin_retire")(&operationErr)
	operationErr = s.beginRetire(ctx, work, read)

	return operationErr
}

// sessionVersionPresent reads, inside tr, whether a session of authorityID
// can still read OpenSearch under version.
func sessionVersionPresent(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	authorityID uuid.UUID,
	version string,
) (bool, error) {
	prefix, err := fdb.PrefixRange(searchSessionVersionPrefix(authorityID, version))
	if err != nil {
		return false, searchReadFailure(ctx, "create session version range", err)
	}

	begin := fdb.Key(searchSessionVersionStart(authorityID, version, now))
	keys, err := transaction.GetRange(
		fdb.KeyRange{Begin: begin, End: prefix.End},
		fdb.RangeOptions{Limit: 1},
	).GetSliceWithError()
	if err != nil {
		return false, searchReadFailure(ctx, "read session version presence", err)
	}

	return len(keys) > 0, nil
}

func (s *SearchAccessRolloutStore) completeScan(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.AccessRollout,
	scan searchdomain.ScanResult,
) error {
	err := s.rolloutStep(
		ctx,
		work,
		read,
		func(transaction fdb.Transaction, record *searchRolloutRecord, _ searchWorkRecord) error {
			now := s.work.clock.Now()

			for _, nodeID := range scan.Nodes {
				if scheduleErr := scheduleExistingSearchChange(
					ctx,
					transaction,
					now,
					work.OrgID,
					nodeID,
					searchChangeAccess,
				); scheduleErr != nil {
					return scheduleErr
				}
			}

			retiring := record.Phase == string(searchdomain.AccessRetiring)
			switch {
			case !scan.Done && retiring:
				record.RetireCursor = scan.NextCursor
			case !scan.Done:
				record.ScanCursor = scan.NextCursor
			case retiring:
				record.ScanComplete, record.VerifyCursor = true, ""
			default:
				record.Phase, record.VerifyCursor = string(searchdomain.AccessVerifying), ""
				startRolloutCollecting(transaction, record.AuthorityID, record.Generation)
			}

			return nil
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.rollout.scan_failed",
			"checkpoint access rollout scan of authority "+work.OrgID.String(),
			uuid.Nil,
			err,
		)
	}

	return nil
}

func (s *SearchAccessRolloutStore) beginRetire(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.AccessRollout,
) error {
	err := s.rolloutStep(
		ctx,
		work,
		read,
		func(transaction fdb.Transaction, record *searchRolloutRecord, _ searchWorkRecord) error {
			if record.Phase != string(searchdomain.AccessVerifying) ||
				record.ActiveVersion != record.CandidateVersion {
				return searchdomain.ErrWorkChanged
			}

			active, sessionErr := sessionVersionPresent(
				ctx,
				transaction,
				s.work.clock.Now(),
				record.AuthorityID,
				record.PreviousVersion,
			)
			if sessionErr != nil {
				return sessionErr
			}

			if active {
				return searchdomain.ErrWorkChanged
			}

			event, eventErr := readPermissionEvent(ctx, transaction, record.AuthorityID)
			if eventErr != nil {
				return eventErr
			}

			record.Phase, record.WriteVersions = string(searchdomain.AccessRetiring), []string{
				record.ActiveVersion,
			}
			record.RetireCursor, record.VerifyCursor, record.ScanComplete = "", "", false
			record.PermissionEventVersion = event

			return nil
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.rollout.retire_failed",
			"begin access retirement of authority "+work.OrgID.String(),
			uuid.Nil,
			err,
		)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.rollout.retiring",
		slog.String("policy_scope_fingerprint", logFingerprint(work.OrgID)),
		slog.String("previous_version", read.PreviousVersion),
	)

	return nil
}
