package foundationdb

import (
	"context"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// projectionSweepOrganizations limits how many organizations one sweep
// step reads.
const projectionSweepOrganizations = 10

// searchProjectionSweep records the environment's sweep of organizations
// for one writer's renderer and format. Cursor records the last
// organization ID the sweep read. Done reports whether the sweep completed.
type searchProjectionSweep struct {
	Renderer int    `json:"renderer"`
	Format   int    `json:"format"`
	Cursor   string `json:"cursor"`
	Done     bool   `json:"done"`
}

func searchProjectionSweepKey() []byte {
	return withPrefix(tuple.Tuple{keySearchProjectionSweep}.Pack())
}

// versionBefore reports whether renderer and format precede this writer's
// renderer and format in version order.
func versionBefore(renderer, format int) bool {
	if renderer != node.SearchRendererVersion {
		return renderer < node.SearchRendererVersion
	}

	return format < searchProjectionFormat
}

// sweepProjections runs one bounded sweep step for this writer. It requests
// activation of this writer's projection for each organization with an
// older projection state, including organizations without pending search
// work. If this writer's sweep already completed, it reads one key and
// does not write. A writer older than the recorded sweep does not run
// the sweep.
func (s *SearchWorkStore) sweepProjections(ctx context.Context) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.sweep_projections")(&operationErr)
	operationErr = s.sweepProjectionsTransaction(ctx)

	return operationErr
}

func (s *SearchWorkStore) sweepProjectionsTransaction(ctx context.Context) error {
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			sweep := searchProjectionSweep{
				Renderer: legacyRenderer,
				Format:   legacyFormat,
				Cursor:   "",
				Done:     false,
			}
			found, err := readSearchRecord(ctx, transaction, searchProjectionSweepKey(), &sweep)
			if err != nil {
				return err
			}

			if !found || versionBefore(sweep.Renderer, sweep.Format) {
				sweep = searchProjectionSweep{
					Renderer: node.SearchRendererVersion,
					Format:   searchProjectionFormat,
					Cursor:   "",
					Done:     false,
				}
			}

			if sweep.Done || sweep.Renderer != node.SearchRendererVersion ||
				sweep.Format != searchProjectionFormat {
				return nil
			}

			organizations, done, err := nextOrganizations(ctx, transaction, sweep.Cursor)
			if err != nil {
				return err
			}

			now := s.clock.Now()

			for _, orgID := range organizations {
				state, _, readErr := readProjectionState(ctx, transaction, orgID)
				if readErr != nil {
					return readErr
				}

				if !state.olderThanWriter() {
					continue
				}

				if requestErr := requestProjectionActivation(
					ctx,
					transaction,
					now,
					orgID,
				); requestErr != nil {
					return requestErr
				}
			}

			if len(organizations) > 0 {
				sweep.Cursor = organizations[len(organizations)-1].String()
			}

			sweep.Done = done
			if done {
				telemetry.L(ctx).InfoContext(
					ctx,
					"search.projection.sweep_completed",
					slog.Int("renderer", sweep.Renderer),
					slog.Int("format", sweep.Format),
				)
			}

			return writeSearchRecord(ctx, transaction, searchProjectionSweepKey(), sweep)
		},
	)

	return err
}
