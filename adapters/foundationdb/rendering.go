package foundationdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"unicode/utf8"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// contentIdentity stores the node, type, revision, projection, and name that
// every page of one read shares.
type contentIdentity struct {
	nodeID     uuid.UUID
	nodeType   string
	revision   string
	projection string
	name       string
}

func boundedSearchName(name string) string {
	if len(name) <= maxSearchNameBytes {
		return name
	}

	end := maxSearchNameBytes
	for end > 0 && !utf8.RuneStart(name[end]) {
		end--
	}

	return name[:end]
}

type nodeContentContextError struct {
	operation string
	err       error
}

func (e nodeContentContextError) Error() string { return e.operation + ": " + e.err.Error() }

func (e nodeContentContextError) Unwrap() error { return e.err }

func contentFailure(
	ctx context.Context,
	event string,
	operation string,
	nodeID uuid.UUID,
	err error,
) error {
	if searchFailureWasLogged(err) {
		return err
	}

	wrapped := fmt.Errorf("%s for node %s: %w", operation, nodeID, err)
	telemetry.L(ctx).ErrorContext(
		ctx,
		event,
		slog.String("err", wrapped.Error()),
		slog.String("node_id", nodeID.String()),
	)

	return loggedSearchError{err: wrapped}
}

func (s *NodeContentStore) checkedContentSnapshot(
	ctx context.Context,
	request searchdomain.ContentRequest,
) (nodeContentSnapshot, error) {
	snapshot, err := s.readSnapshot(ctx, request.NodeID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nodeContentSnapshot{}, nodeContentContextError{
				operation: "read search content for node " + request.NodeID.String(),
				err:       err,
			}
		}

		return nodeContentSnapshot{}, contentFailure(
			ctx,
			"search.content.read_failed",
			"read search content",
			request.NodeID,
			err,
		)
	}

	if snapshot.revision <= 0 ||
		request.ProjectionConfig != "" && request.ProjectionConfig != snapshot.projectionID {
		return nodeContentSnapshot{}, nodeContentContextError{
			operation: "validate revision and projection for node " + request.NodeID.String(),
			err:       node.ErrContentChanged,
		}
	}

	if request.SearchGeneration > 0 && request.SearchGeneration != snapshot.generation {
		return nodeContentSnapshot{}, searchdomain.ErrWorkChanged
	}

	if len(request.AccessVersions) > 0 &&
		!slices.Equal(request.AccessVersions, snapshot.access.Versions) {
		return nodeContentSnapshot{}, searchdomain.ErrWorkChanged
	}

	return snapshot, nil
}
