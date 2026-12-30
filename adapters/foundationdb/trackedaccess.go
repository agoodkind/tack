package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// recordCompiledAccess calls checkRegisteredPages and logs
// search.access.pages_checked at Debug with the node ID, state, and
// generation. It calls skipAccessPages for registeredPagesStored and
// rewriteAccessPages for registeredPagesUntracked or registeredPagesDiffer.
// It returns an error with the node ID for registeredPagesUnchecked or any
// value outside the declared constants.
func recordCompiledAccess(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	state searchAccessRecord,
	compiled node.SearchAccess,
) (searchdomain.Work, error) {
	check := checkRegisteredPages(state, compiled, work.Generation)
	telemetry.L(ctx).DebugContext(
		ctx,
		"search.access.pages_checked",
		slog.String("node_id", work.NodeID.String()),
		slog.String("pages", check.State.String()),
		slog.Int64("generation", check.Generation),
	)
	switch check.State {
	case registeredPagesStored:
		return skipAccessPages(ctx, transaction, work, compiled, check.Generation)
	case registeredPagesUntracked, registeredPagesDiffer:
		return rewriteAccessPages(ctx, transaction, work, compiled)
	case registeredPagesUnchecked:
		wrapped := fmt.Errorf(
			"%w %s returned unchecked state",
			errRegisteredPagesCheckForNode,
			work.NodeID,
		)
		slog.ErrorContext(
			ctx,
			"foundationdb.record_compiled_access_failed",
			slog.Any("err", wrapped),
		)

		return work, wrapped
	default:
		wrapped := fmt.Errorf(
			"%w %s returned state %s",
			errRegisteredPagesCheckForNode,
			work.NodeID,
			check.State,
		)
		slog.ErrorContext(
			ctx,
			"foundationdb.record_compiled_access_failed",
			slog.Any("err", wrapped),
		)

		return work, wrapped
	}
}

// skipAccessPages records compiled at generation with only dependents
// pending. It ends page access tracking and returns work in the dependents
// phase.
func skipAccessPages(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	compiled node.SearchAccess,
	generation int64,
) (searchdomain.Work, error) {
	access := compiled
	access.Generation = generation
	state := searchAccessRecord{
		Access:            access,
		PagesPending:      false,
		DependentsPending: true,
		PageAccess:        nil,
		PageAccessTracked: false,
	}
	if err := writeSearchRecord(
		ctx,
		transaction,
		searchAccessKey(work.OrgID, work.NodeID),
		state,
	); err != nil {
		return work, err
	}

	next := work
	next.Phase, next.Cursor = searchdomain.PhaseDependents, ""

	return next, nil
}

// rewriteAccessPages records compiled at the work generation with pages and
// dependents pending.
// It ends page access tracking and returns work in the pages phase at the
// first issued document.
func rewriteAccessPages(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	compiled node.SearchAccess,
) (searchdomain.Work, error) {
	access := compiled
	access.Generation = work.Generation
	state := searchAccessRecord{
		Access:            access,
		PagesPending:      true,
		DependentsPending: true,
		PageAccess:        nil,
		PageAccessTracked: false,
	}
	if err := writeSearchRecord(
		ctx,
		transaction,
		searchAccessKey(work.OrgID, work.NodeID),
		state,
	); err != nil {
		return work, err
	}

	next := work
	next.Phase, next.Cursor = searchdomain.PhasePages, ""

	return next, nil
}
