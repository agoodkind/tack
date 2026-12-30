package foundationdb

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"goodkind.io/tack/core/domain/search"
)

func issuedDocumentRange(ctx context.Context, work search.Work) (fdb.SelectorRange, error) {
	revision, err := strconv.ParseInt(work.Revision, 10, 64)
	if err != nil {
		return fdb.SelectorRange{}, searchReadFailure(ctx, "parse work revision", err)
	}

	all, err := fdb.PrefixRange(searchIssuedPrefix(work.OrgID, work.NodeID))
	if err != nil {
		return fdb.SelectorRange{}, searchReadFailure(ctx, "create issued range", err)
	}

	current, err := fdb.PrefixRange(searchIssuedRevisionPrefix(work.OrgID, work.NodeID, revision))
	if err != nil {
		return fdb.SelectorRange{}, searchReadFailure(ctx, "create issued revision range", err)
	}

	switch {
	case work.Class == search.WorkClassCleanup && work.Deleted:
		return fdb.SelectorRange{
			Begin: fdb.FirstGreaterOrEqual(all.Begin),
			End:   fdb.FirstGreaterOrEqual(all.End),
		}, nil
	case work.Class == search.WorkClassCleanup:
		return fdb.SelectorRange{
			Begin: fdb.FirstGreaterOrEqual(all.Begin),
			End:   fdb.FirstGreaterOrEqual(current.Begin),
		}, nil
	case work.Class == search.WorkClassAccess:
		begin := fdb.FirstGreaterOrEqual(all.Begin)
		if work.Cursor != "" {
			after, parseErr := issuedCursorKey(ctx, work)
			if parseErr != nil {
				return fdb.SelectorRange{}, parseErr
			}

			begin = fdb.FirstGreaterThan(fdb.Key(after))
		}

		return fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(all.End)}, nil
	default:
		return fdb.SelectorRange{}, errWorkClassHasNoIssuedDocuments
	}
}

// issuedCursor encodes the identity of the last checkpointed document.
func issuedCursor(document search.IssuedDocument) string {
	return base64.RawURLEncoding.EncodeToString(
		tuple.Tuple{document.Revision, document.Ordinal, document.Projection}.Pack(),
	)
}

// issuedCursorKey decodes an access cursor into the issued key of the last
// checkpointed document.
func issuedCursorKey(ctx context.Context, work search.Work) ([]byte, error) {
	encoded, err := base64.RawURLEncoding.DecodeString(work.Cursor)
	if err != nil {
		return nil, searchReadFailure(ctx, "decode issued cursor", err)
	}

	values, err := tuple.Unpack(encoded)
	if err != nil {
		return nil, searchReadFailure(ctx, "unpack issued cursor", err)
	}

	if len(values) != revisionFields {
		return nil, searchReadFailure(
			ctx,
			"decode issued cursor",
			fmt.Errorf("%w %d values", errIssuedCursorHas, len(values)),
		)
	}

	revision, revisionOK := values[0].(int64)
	ordinal, ordinalOK := values[1].(int64)
	projection, projectionOK := values[2].(string)
	if !revisionOK || !ordinalOK || !projectionOK || ordinal < 0 {
		return nil, searchReadFailure(ctx, "decode issued cursor", errIssuedCursorIdentityIsInvalid)
	}

	return searchIssuedKey(work.OrgID, work.NodeID, revision, uint64(ordinal), projection), nil
}

func decodeIssuedDocument(ctx context.Context, item fdb.KeyValue) (search.IssuedDocument, error) {
	values, err := tuple.Unpack(stripPrefix(item.Key))
	if err != nil {
		return search.IssuedDocument{}, searchReadFailure(ctx, "unpack issued-document key", err)
	}

	if len(values) != issuedFields {
		wrapped := fmt.Errorf("%w %d values", errIssuedDocumentKeyHas, len(values))
		slog.ErrorContext(
			ctx,
			"foundationdb.decode_issued_document_failed",
			slog.Any("err", wrapped),
		)

		return search.IssuedDocument{}, wrapped
	}

	revision, revisionOK := values[3].(int64)
	ordinal, ordinalOK := values[4].(int64)
	projection, projectionOK := values[5].(string)
	if !revisionOK || !ordinalOK || !projectionOK || ordinal < 0 || len(item.Value) == 0 {
		return search.IssuedDocument{}, errIssuedDocumentIdentityIsInvalid
	}

	return search.IssuedDocument{
		DocumentID: string(item.Value),
		Revision:   revision,
		Ordinal:    uint64(ordinal),
		Projection: projection,
	}, nil
}
