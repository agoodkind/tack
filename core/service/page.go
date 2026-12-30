package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

const (
	// summaryNameBytes bounds the name of one returned summary.
	summaryNameBytes = 256
	// resultOverheadBytes reserves bytes for list item fields and formatting
	// beyond the summary name and node type.
	resultOverheadBytes = 160
	// responseReserveBytes bounds the rendered header and continuation cursor.
	responseReserveBytes = 512
)

// pageState is the bounded progress of one public page.
type pageState struct {
	results   []node.Summary
	resultIDs []uuid.UUID
	visited   []uuid.UUID
	seen      map[uuid.UUID]bool
	bytes     int
	position  json.RawMessage
	full      bool
	// pending is true when the page stops with raw hits after page.position.
	pending bool
}

// ResultBytes returns the byte budget for rendering one search result.
//
// The budget includes the node name, type, and formatting. An issue
// named Alpha needs ten bytes of text plus the formatting allowance.
//
//	170
func ResultBytes(summary node.Summary) int {
	return len(summary.Name) + len(summary.NodeType) + resultOverheadBytes
}

// advance reads at most MaxBatches raw batches after the session position.
// It authorizes each new node from current FoundationDB data and commits the
// consumed position before returning. Within MaxBatches, it reads one more
// batch under the same PIT for a full page with pending false. An empty
// batch completes the session without a cursor; closeSnapshot deletes the
// PIT after commit. If the extra batch has hits, page.position stays at the
// last consumed hit's sort, and the next page returns those hits once in
// order. advance skips the extra read when pending is true.
func (s *SearchQueryService) advance(
	ctx context.Context,
	session searchdomain.Session,
	filter searchdomain.AccessFilter,
) (SearchPage, error) {
	page := pageState{
		results:   nil,
		resultIDs: nil,
		visited:   nil,
		seen:      map[uuid.UUID]bool{},
		bytes:     responseReserveBytes,
		position:  session.Sort,
		full:      false,
		pending:   false,
	}
	snapshot := session.Snapshot
	complete := false

	reads := 0
	for ; reads < s.settings.MaxBatches && !page.full; reads++ {
		raw, err := s.readBatch(ctx, session, snapshot, page.position)
		if err != nil {
			return SearchPage{}, err
		}

		snapshot.PITID = raw.PITID
		if len(raw.Hits) == 0 {
			complete = true

			break
		}

		if err := s.consumeBatch(ctx, session, filter, raw.Hits, &page); err != nil {
			return SearchPage{}, err
		}
	}

	if page.full && !page.pending && reads < s.settings.MaxBatches {
		raw, err := s.readBatch(ctx, session, snapshot, page.position)
		if err != nil {
			return SearchPage{}, err
		}

		snapshot.PITID = raw.PITID
		complete = len(raw.Hits) == 0
	}

	commit := searchdomain.PageCommit{
		Sort:      page.position,
		PITID:     snapshot.PITID,
		Visited:   page.visited,
		ResultIDs: page.resultIDs,
		Complete:  complete,
	}
	committed, err := s.ports.Sessions.CommitPage(ctx, session.ID, session.Version, commit)
	if errors.Is(err, searchdomain.ErrSessionChanged) {
		return s.replay(ctx, session, session.Version, filter)
	}

	if err != nil {
		return SearchPage{}, queryFailure(ctx, "commit search page", session.ID, err)
	}

	if complete {
		if closeErr := s.closeSnapshot(ctx, snapshot); closeErr != nil {
			telemetry.L(ctx).ErrorContext(
				ctx,
				"search.snapshot.close_failed",
				slog.String("err", closeErr.Error()),
				slog.String("session_id", session.ID.String()),
			)
		}
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.page.returned",
		slog.String("session_id", session.ID.String()),
		slog.Uint64("version", committed.Version),
		slog.Int("results", len(page.results)),
		slog.Bool("complete", complete),
	)

	return SearchPage{
		SessionID:   session.ID,
		NextVersion: committed.Version,
		Results:     page.results,
		Complete:    complete,
	}, nil
}
