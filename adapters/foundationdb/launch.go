package foundationdb

import (
	"context"
	"errors"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// BeginRebuild records one replacement of the serving index and schedules
// its rebuild work item in the same transaction.
//
// The stored record refuses every other replacement until the old index is
// retired. A restored replacement also increments the restore epoch, which
// every session binds.
//
//   - The serving index can remain active during a copy.
func (s *SearchRebuildStore) BeginRebuild(
	ctx context.Context,
	request searchdomain.BeginRebuild,
) (searchdomain.Rebuild, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.begin")(&operationErr)
	rebuild, operationErr := s.beginRebuild(ctx, request)

	return rebuild, operationErr
}

func rebuildConflict(err error, found bool) error {
	if err != nil {
		return err
	}

	if found {
		return searchdomain.ErrRebuildInProgress
	}

	return nil
}

func (s *SearchRebuildStore) beginRebuild(
	ctx context.Context,
	request searchdomain.BeginRebuild,
) (searchdomain.Rebuild, error) {
	var rebuild searchdomain.Rebuild
	var err error
	if err := request.Validate(); err != nil {
		return rebuild, searchStorageError(
			ctx,
			"search.rebuild.request_invalid",
			"validate index replacement",
			uuid.Nil,
			err,
		)
	}

	identifier := uuid.Must(uuid.NewV7())
	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			if _, found, readErr := readRebuild(ctx, transaction); readErr != nil || found {
				return rebuildConflict(readErr, found)
			}

			serving, readErr := transaction.Get(fdb.Key(searchIndexKey())).Get()
			if readErr != nil {
				return searchReadFailure(ctx, "read serving search index", readErr)
			}

			if len(serving) == 0 {
				return searchdomain.ErrNoServingIndex
			}

			generation, counterErr := incrementSearchCounter(
				ctx,
				transaction,
				searchRebuildGenerationKey(),
			)
			if counterErr != nil {
				return counterErr
			}

			if request.Restored {
				if _, epochErr := incrementSearchCounter(
					ctx,
					transaction,
					searchRestoreEpochKey(),
				); epochErr != nil {
					return epochErr
				}
			}

			rebuild = searchdomain.Rebuild{
				ID:            identifier,
				Mode:          request.Mode,
				State:         searchdomain.RebuildCreating,
				SourceIndex:   string(serving),
				TargetIndex:   replacementIndexPrefix + identifier.String(),
				ScanCursor:    "",
				VerifyCursor:  "",
				Failure:       "",
				PrimaryShards: request.PrimaryShards,
				RoutingShards: request.RoutingShards,
				Replicas:      request.Replicas,
				ScanComplete:  false,
				Paused:        false,
				Restored:      request.Restored,
				PausedAt:      s.work.clock.Now().UTC(),
				Generation:    generation,
				Initiation:    request.Initiation,
			}

			return s.scheduleRebuild(ctx, transaction, rebuild)
		},
	)
	if errors.Is(err, searchdomain.ErrRebuildInProgress) ||
		errors.Is(err, searchdomain.ErrNoServingIndex) {
		return rebuild, err
	}

	if err != nil {
		return rebuild, searchStorageError(
			ctx,
			"search.rebuild.begin_failed",
			"begin index replacement",
			uuid.Nil,
			err,
		)
	}

	logRebuildStart(ctx, rebuild, request.Reason)

	return rebuild, nil
}

func logRebuildStart(ctx context.Context, rebuild searchdomain.Rebuild, reason string) {
	telemetry.L(ctx).InfoContext(
		ctx,
		"search.rebuild.begun",
		slog.String("rebuild_id", rebuild.ID.String()),
		slog.String("mode", string(rebuild.Mode)),
		slog.String("index", rebuild.SourceIndex),
		slog.String("target_index", rebuild.TargetIndex),
		slog.Bool("restored", rebuild.Restored),
		slog.String("reason", reason),
	)
}
