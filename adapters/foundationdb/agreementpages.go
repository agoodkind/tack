package foundationdb

import (
	"context"
	"slices"
	"strconv"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// hasIssuedDocuments reports whether the node has an issued page document,
// using one bounded read inside tr.
func hasIssuedDocuments(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (bool, error) {
	keyRange, err := fdb.PrefixRange(searchIssuedPrefix(orgID, nodeID))
	if err != nil {
		return false, searchReadFailure(ctx, "create issued range of node "+nodeID.String(), err)
	}

	items, err := transaction.GetRange(keyRange, fdb.RangeOptions{Limit: 1}).GetSliceWithError()
	if err != nil {
		return false, searchReadFailure(ctx, "read issued documents of node "+nodeID.String(), err)
	}

	return len(items) > 0, nil
}

// trackRegisteredAccess returns state with page access tracking updated for
// one registered page.
// It returns state unchanged when tracking is off.
// It records the first page's access in PageAccess.
// It keeps the lowest registered generation while later pages match the
// recorded versions and keys.
// When versions or keys differ, it clears PageAccess and turns tracking off.
func trackRegisteredAccess(
	state searchAccessRecord,
	registered node.SearchAccess,
) searchAccessRecord {
	if !state.PageAccessTracked {
		return state
	}

	if state.PageAccess == nil {
		recorded := node.SearchAccess{
			Versions:   slices.Clone(registered.Versions),
			Keys:       slices.Clone(registered.Keys),
			Generation: registered.Generation,
		}
		state.PageAccess = &recorded

		return state
	}

	if !sameAccess(*state.PageAccess, registered) {
		state.PageAccess, state.PageAccessTracked = nil, false

		return state
	}

	lowest := *state.PageAccess
	lowest.Generation = min(lowest.Generation, registered.Generation)
	state.PageAccess = &lowest

	return state
}

// samePageTracking reports whether both records match in PageAccessTracked
// and PageAccess.
// PageAccess matches when both lack it or its versions, keys, and
// generation match.
func samePageTracking(first, second searchAccessRecord) bool {
	if first.PageAccessTracked != second.PageAccessTracked {
		return false
	}

	if first.PageAccess == nil || second.PageAccess == nil {
		return first.PageAccess == nil && second.PageAccess == nil
	}

	return sameAccess(*first.PageAccess, *second.PageAccess) &&
		first.PageAccess.Generation == second.PageAccess.Generation
}

// registeredPagesState reports how a node's issued pages compare with
// compiled access
// according to page access tracking.
type registeredPagesState uint8

const (
	// registeredPagesUnchecked is the zero value that
	// checkRegisteredPages never returns.
	// recordCompiledAccess returns an error when it receives this state.
	registeredPagesUnchecked registeredPagesState = iota
	// registeredPagesStored indicates that every issued page already
	// stores the compiled access
	// or the node has not registered any pages.
	registeredPagesStored
	// registeredPagesUntracked indicates that tracking is off or a page
	// repair is pending.
	registeredPagesUntracked
	// registeredPagesDiffer indicates that registered pages store other
	// versions or keys.
	registeredPagesDiffer
)

// String returns the state name for the Debug log.
//
// The label indicates how registered pages compare with compiled access.
//
//   - The stored state yields "stored".
func (state registeredPagesState) String() string {
	switch state {
	case registeredPagesUnchecked:
		return "unchecked"
	case registeredPagesStored:
		return "stored"
	case registeredPagesUntracked:
		return "untracked"
	case registeredPagesDiffer:
		return "differ"
	default:
		return "invalid " + strconv.Itoa(int(state))
	}
}

// registeredPagesCheck uses State to report how registered pages compare
// with compiled access.
// Generation is the lowest registered page generation when State is
// registeredPagesStored
// and registered pages exist; otherwise, it is the work generation.
type registeredPagesCheck struct {
	State      registeredPagesState
	Generation int64
}

// checkRegisteredPages compares registered pages with compiled and returns
// their state. For registeredPagesStored with registered pages, it returns
// their lowest generation. Otherwise, it returns generation.
func checkRegisteredPages(
	state searchAccessRecord,
	compiled node.SearchAccess,
	generation int64,
) registeredPagesCheck {
	switch {
	case !state.PageAccessTracked || state.PagesPending:
		return registeredPagesCheck{State: registeredPagesUntracked, Generation: generation}
	case state.PageAccess == nil:
		return registeredPagesCheck{State: registeredPagesStored, Generation: generation}
	case !sameAccess(*state.PageAccess, compiled):
		return registeredPagesCheck{State: registeredPagesDiffer, Generation: generation}
	default:
		return registeredPagesCheck{
			State:      registeredPagesStored,
			Generation: state.PageAccess.Generation,
		}
	}
}
