package foundationdb

import (
	"bytes"
	"context"
	"encoding/base64"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// scheduleRescannedNode schedules the content or access work the scan
// requested for one node. affected reports whether the node matches the
// scan's content selection.
func scheduleRescannedNode(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	state searchScanRecord,
	affected bool,
) error {
	if allContent(state) || affected {
		if err := scheduleExistingSearchChange(
			ctx,
			transaction,
			now,
			orgID,
			nodeID,
			searchChangeContent,
		); err != nil {
			return err
		}
	}

	if state.Access {
		return scheduleExistingSearchChange(
			ctx,
			transaction,
			now,
			orgID,
			nodeID,
			searchChangeAccess,
		)
	}

	return nil
}

// advanceScan updates the scan checkpoint in state from scan and reports
// whether the rescan finished. A page that is not the last page sets the
// cursor to the page's next cursor. The last page of a first pass with a
// Stop cursor starts the wrapped pass at the first node.
func advanceScan(
	ctx context.Context,
	state *searchScanRecord,
	scan searchdomain.ScanResult,
) (bool, error) {
	if state.Wrapped {
		passedStop, err := scanPassedStop(ctx, scan.NextCursor, state.Stop)
		if err != nil {
			return false, err
		}

		if scan.Done || passedStop {
			return true, nil
		}

		state.Cursor = scan.NextCursor

		return false, nil
	}

	if !scan.Done {
		state.Cursor = scan.NextCursor

		return false, nil
	}

	if state.Stop == "" {
		return true, nil
	}

	state.Wrapped, state.Cursor = true, ""

	return false, nil
}

// scanPassedStop reports whether the last node key of a page sorts at or
// after stop. An empty next cursor marks a final page and reports true.
func scanPassedStop(ctx context.Context, next, stop string) (bool, error) {
	if next == "" {
		return true, nil
	}

	nextKey, err := base64.RawURLEncoding.DecodeString(next)
	if err != nil {
		return false, searchReadFailure(ctx, "decode scan cursor", err)
	}

	stopKey, err := base64.RawURLEncoding.DecodeString(stop)
	if err != nil {
		return false, searchReadFailure(ctx, "decode scan stop", err)
	}

	return bytes.Compare(nextKey, stopKey) >= 0, nil
}
