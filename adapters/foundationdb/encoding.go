package foundationdb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// legacyRenderer is the renderer version for an organization without a
// projection state record. Earlier releases wrote the organization's pages
// without recording a renderer version.
const legacyRenderer = 0

// legacyFormat is the projection format of an organization without a
// projection state record. Its digest is the sum at searchProjectionKey.
const legacyFormat = 1

// searchProjectionState records one organization's active projection.
// Renderer identifies the text its pages use. Digest stores the hex sum
// of every property definition's and node type's contributions under
// Format. Activation records the rescan generation that activated the
// state. Each activation produces a new projection identity.
type searchProjectionState struct {
	Renderer   int    `json:"renderer"`
	Format     int    `json:"format"`
	Digest     string `json:"digest"`
	Activation int64  `json:"activation"`
}

type projectionIdentityInput struct {
	Pagination int    `json:"pagination"`
	Renderer   int    `json:"renderer"`
	Format     int    `json:"format"`
	Digest     string `json:"digest"`
	Activation int64  `json:"activation"`
}

func searchProjectionStateKey(orgID uuid.UUID) []byte {
	return withPrefix(tuple.Tuple{keySearchProjectionState, orgID.String()}.Pack())
}

// readProjectionState reads the organization's projection state.
// It returns the legacy renderer and format when the record does not exist.
func readProjectionState(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
) (searchProjectionState, bool, error) {
	state := searchProjectionState{
		Renderer:   legacyRenderer,
		Format:     legacyFormat,
		Digest:     "",
		Activation: 0,
	}
	found, err := readSearchRecord(ctx, transaction, searchProjectionStateKey(orgID), &state)

	return state, found, err
}

// projectionVersion returns the identity of the organization's active
// projection with one point read. It returns an error that wraps
// [node.ErrContentChanged] when this writer does not use the active
// renderer and format.
func projectionVersion(ctx context.Context, tr fdb.Transaction, orgID uuid.UUID) (string, error) {
	state, _, err := readProjectionState(ctx, tr, orgID)
	if err != nil {
		return "", err
	}

	if !state.writerProjection() {
		telemetry.L(ctx).InfoContext(
			ctx,
			"search.projection.inactive",
			slog.String("org_id", orgID.String()),
			slog.Int("renderer", state.Renderer),
			slog.Int("format", state.Format),
		)

		return "", loggedSearchError{err: inactiveProjectionError{orgID: orgID, state: state}}
	}

	return state.identity(ctx)
}

// inactiveProjectionError reports an organization's active projection
// that this writer does not produce. It matches [node.ErrContentChanged].
type inactiveProjectionError struct {
	orgID uuid.UUID
	state searchProjectionState
}

func (e inactiveProjectionError) Error() string {
	return fmt.Sprintf(
		"organization %s uses search renderer %d format %d, and this writer uses renderer %d format %d: %s",
		e.orgID,
		e.state.Renderer,
		e.state.Format,
		node.SearchRendererVersion,
		searchProjectionFormat,
		node.ErrContentChanged.Error(),
	)
}

// Unwrap returns [node.ErrContentChanged].
//
// The caller can detect that the projection changed during a read.
//
//   - A cursor from an older projection yields node.ErrContentChanged.
func (e inactiveProjectionError) Unwrap() error { return node.ErrContentChanged }

// writerProjection reports whether state uses this writer's renderer and
// format.
func (state searchProjectionState) writerProjection() bool {
	return state.Renderer == node.SearchRendererVersion && state.Format == searchProjectionFormat
}

// olderThanWriter reports whether state's renderer and format precede
// this writer's renderer and format in version order.
func (state searchProjectionState) olderThanWriter() bool {
	return versionBefore(state.Renderer, state.Format)
}

// identity returns the SHA-256 hash of the pagination version, Renderer,
// Format, Digest, and Activation. Content cursors, page document IDs, and
// checkpoints record this projection identity.
func (state searchProjectionState) identity(ctx context.Context) (string, error) {
	encoded, err := json.Marshal(projectionIdentityInput{
		Pagination: searchCursorVersion,
		Renderer:   state.Renderer,
		Format:     state.Format,
		Digest:     state.Digest,
		Activation: state.Activation,
	})
	if err != nil {
		return "", searchReadFailure(ctx, "encode projection identity", err)
	}

	sum := sha256.Sum256(encoded)

	return hex.EncodeToString(sum[:]), nil
}
