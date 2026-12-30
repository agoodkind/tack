package foundationdb

import (
	"context"

	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/searchaccess"
)

// SearchQueryAccess resolves entry point authority and compiles caller
// access for public search with policies. A failure with FoundationDB error
// 1031 or [context.DeadlineExceeded] also wraps
// [searchdomain.ErrEngineUnavailable]. Every other failure returns
// unchanged.
type SearchQueryAccess struct {
	policies *searchaccess.PolicySet
}

// NewSearchQueryAccess creates the caller access reader of public search.
//
// The reader resolves entry points before filtering documents.
//
//   - The reader can resolve the authority for an entry point.
func NewSearchQueryAccess(policies *searchaccess.PolicySet) *SearchQueryAccess {
	return &SearchQueryAccess{policies: policies}
}

// EntryAuthority returns the permission authority of one entry point.
//
// The authority determines which policy applies to the query.
//
//   - Two entry points can share one authority.
func (a *SearchQueryAccess) EntryAuthority(
	ctx context.Context,
	entryPointID uuid.UUID,
) (uuid.UUID, error) {
	authority, err := a.policies.EntryAuthority(ctx, entryPointID)
	if err != nil {
		return uuid.Nil, classifySearchTimeout(err)
	}

	return authority, nil
}

// Query returns the caller's access filter for one query.
//
// The filter restricts which documents the caller can read.
//
//   - A filter can restrict results to one caller.
func (a *SearchQueryAccess) Query(
	ctx context.Context,
	request searchaccess.AccessRequest,
) (searchdomain.AccessFilter, error) {
	filter, err := a.policies.Query(ctx, request)
	if err != nil {
		return searchdomain.AccessFilter{}, classifySearchTimeout(err)
	}

	return filter, nil
}
