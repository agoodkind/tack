package foundationdb

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// searchScanBegin returns the first key selector of a scan page. An empty
// cursor selects the start of keyRange. A cursor must decode to a key inside
// keyRange, and the page starts after that key.
func searchScanBegin(
	ctx context.Context,
	orgID uuid.UUID,
	keyRange fdb.KeyRange,
	cursor string,
) (fdb.KeySelector, error) {
	if cursor == "" {
		return fdb.FirstGreaterOrEqual(keyRange.Begin), nil
	}

	lastKey, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return fdb.KeySelector{}, contentFailure(
			ctx,
			"search.scan.cursor_invalid",
			"decode search scan cursor",
			orgID,
			err,
		)
	}

	if bytes.Compare(lastKey, keyRange.Begin.FDBKey()) < 0 ||
		bytes.Compare(lastKey, keyRange.End.FDBKey()) >= 0 {
		rangeErr := errCursorKeyIsOutsideTheOrganizationNodeRange

		return fdb.KeySelector{}, contentFailure(
			ctx,
			"search.scan.cursor_invalid",
			"validate search scan cursor",
			orgID,
			rangeErr,
		)
	}

	return fdb.FirstGreaterThan(fdb.Key(lastKey)), nil
}

func decodeSearchScan(
	ctx context.Context,
	orgID uuid.UUID,
	items []fdb.KeyValue,
	limit int,
) (searchdomain.ScanResult, error) {
	done := len(items) <= limit
	if !done {
		items = items[:limit]
	}

	scan := searchdomain.ScanResult{
		Nodes:      make([]uuid.UUID, 0, len(items)),
		NextCursor: "",
		Done:       done,
	}
	for _, item := range items {
		values, err := tuple.Unpack(stripPrefix(item.Key))
		if err != nil {
			return searchdomain.ScanResult{}, contentFailure(
				ctx,
				"search.scan.key_invalid",
				"decode search scan key",
				orgID,
				err,
			)
		}

		if len(values) < inspectionNodeFields {
			err := fmt.Errorf("%w %d tuple values", errNodeRecordKeyHas, len(values))

			return searchdomain.ScanResult{}, contentFailure(
				ctx,
				"search.scan.key_invalid",
				"decode search scan key",
				orgID,
				err,
			)
		}

		nodeIDText, ok := values[3].(string)
		if !ok {
			err := errNodeRecordKeyHasNoNodeIdentifier

			return searchdomain.ScanResult{}, contentFailure(
				ctx,
				"search.scan.identity_invalid",
				"decode search scan node ID",
				orgID,
				err,
			)
		}

		nodeID, err := uuid.Parse(nodeIDText)
		if err != nil {
			return searchdomain.ScanResult{}, contentFailure(
				ctx,
				"search.scan.identity_invalid",
				"parse search scan node ID",
				orgID,
				err,
			)
		}

		scan.Nodes = append(scan.Nodes, nodeID)
	}

	if !done && len(items) > 0 {
		scan.NextCursor = base64.RawURLEncoding.EncodeToString(items[len(items)-1].Key)
	}

	return scan, nil
}
