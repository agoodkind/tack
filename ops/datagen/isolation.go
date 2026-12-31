package datagen

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/google/uuid"
)

// putAccessNodes creates count nodes that store accessPhrase.
func putAccessNodes(ctx context.Context, fixture searchFixture, namePrefix string, count int) (
	[]uuid.UUID,
	error,
) {
	nodes := make([]uuid.UUID, 0, count)
	for number := range count {
		nodeID, err := fixture.put(ctx, namePrefix+strconv.Itoa(number), accessPhrase, "")
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, nodeID)
	}
	return nodes, nil
}

// isolated requires every allowed node and rejects every forbidden node across
// all search pages for accessPhrase. It reads each result's resolve record and
// rejects a result when its organization differs from the fixture organization.
func (r searchRun) isolated(ctx context.Context, allowed, forbidden []uuid.UUID) error {
	results, err := traverseSearch(
		ctx,
		r.driver,
		r.identities(),
		r.token,
		r.entry,
		accessPhrase,
		r.limits,
	)
	if err != nil {
		return err
	}
	for _, nodeID := range allowed {
		if !slices.Contains(results, nodeID) {
			return fmt.Errorf("search %q under %s omitted node %s", accessPhrase, r.entry, nodeID)
		}
	}
	for _, nodeID := range forbidden {
		if slices.Contains(results, nodeID) {
			return fmt.Errorf(
				"search %q under %s returned node %s of another organization",
				accessPhrase,
				r.entry,
				nodeID,
			)
		}
	}
	for _, nodeID := range results {
		resolved, err := r.fixture.stores.Views.Resolve(ctx, nodeID)
		if err != nil {
			return loggedError(
				ctx,
				"qa datagen: resolve search result "+nodeID.String()+" under "+r.entry,
				err,
			)
		}
		if resolved.OrgID != r.fixture.orgID {
			return fmt.Errorf(
				"search %q under %s returned node %s of org %s, want org %s",
				accessPhrase,
				r.entry,
				nodeID,
				resolved.OrgID,
				r.fixture.orgID,
			)
		}
	}
	return nil
}

// refused requires one tack_search call to fail with an authorization
// refusal that isAuthorizationRefusal accepts. The call reads the entry
// argument name from the caller's tools/list schema first, and any failure of
// that read fails the check. A result page, any other tool error, or a
// transport failure also fails the check.
func (r searchRun) refused(ctx context.Context, token, entry, cursor string) error {
	argument, err := r.driver.searchEntryArgument(ctx, token)
	if err != nil {
		return loggedError(
			ctx,
			"qa datagen: read the tack_search schema of a caller under "+entry,
			err,
		)
	}
	arguments := map[string]string{argument: entry, "query": accessPhrase}
	if cursor != "" {
		arguments["cursor"] = cursor
	}
	_, err = r.driver.callSearchArguments(ctx, token, arguments)
	if err == nil {
		return fmt.Errorf(
			"search under %s with argument %s returned a page to a caller without access",
			entry,
			argument,
		)
	}
	if isAuthorizationRefusal(err, entry) {
		return nil
	}
	return loggedError(
		ctx,
		"qa datagen: search under "+entry+" failed without an authorization refusal",
		err,
	)
}
