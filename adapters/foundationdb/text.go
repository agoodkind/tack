package foundationdb

import (
	"context"
	"errors"
	"strconv"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/searchaccess"
	"goodkind.io/tack/core/telemetry"
)

// maxSearchNameBytes bounds the name prefix stored for lexical boosting.
const maxSearchNameBytes = 512

// NodeContentStore reads bounded pages of node search text from
// FoundationDB.
type NodeContentStore struct {
	db       fdb.Database
	policies *searchaccess.PolicySet
}

// NewNodeContentStore creates the node content reader.
//
// The reader uses the supplied policies to check access.
//
//   - The reader can fetch the first page of a revision.
func NewNodeContentStore(db fdb.Database, policies *searchaccess.PolicySet) *NodeContentStore {
	return &NodeContentStore{db: db, policies: policies}
}

// Content returns one bounded UTF-8 page of the node's current revision.
//
// It returns ErrContentChanged when the request or cursor belongs to
// another revision or projection. It returns ErrWorkChanged when the
// requested search generation or access versions differ from the stored
// ones. It returns ErrNotFound after deletion.
//
//   - A stale revision can produce ErrContentChanged.
func (s *NodeContentStore) Content(
	ctx context.Context,
	request searchdomain.ContentRequest,
) (node.ContentPage, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_content.read")(&operationErr)
	page, operationErr := s.content(ctx, request)

	return page, operationErr
}

func (s *NodeContentStore) content(
	ctx context.Context,
	request searchdomain.ContentRequest,
) (node.ContentPage, error) {
	var page node.ContentPage
	snapshot, err := s.checkedContentSnapshot(ctx, request)
	if err != nil {
		return page, err
	}

	render, err := node.RenderSearchText(
		ctx,
		node.SearchSource{
			OrgID:       snapshot.node.OrgID,
			NodeID:      request.NodeID,
			NodeType:    snapshot.nodeType,
			Name:        snapshot.node.Name,
			Properties:  snapshot.node.Props,
			Definitions: snapshot.definitions,
		},
	)
	if err != nil {
		return page, nodeContentContextError{
			operation: "render search text for node " + request.NodeID.String(),
			err:       err,
		}
	}

	revision := strconv.FormatInt(snapshot.revision, 10)

	for index := range render.Diagnostics {
		render.Diagnostics[index].Revision = revision
		render.Diagnostics[index].ProjectionVersion = snapshot.projectionID
	}

	position, err := contentPosition(ctx, request, revision, snapshot.projectionID)
	if errors.Is(err, node.ErrContentChanged) {
		return page, nodeContentContextError{
			operation: "validate content cursor for node " + request.NodeID.String(),
			err:       err,
		}
	}

	if err != nil {
		return page, contentFailure(
			ctx,
			"search.content.cursor_invalid",
			"validate content cursor",
			request.NodeID,
			err,
		)
	}

	access, err := compileSearchAccess(
		ctx,
		s.policies,
		snapshot.access.Versions,
		snapshot.node.OrgID,
		request.NodeID,
		snapshot.generation,
	)
	if err != nil {
		return page, nodeContentContextError{
			operation: "compile search access for node " + request.NodeID.String(),
			err:       err,
		}
	}

	identity := contentIdentity{
		nodeID:     request.NodeID,
		nodeType:   snapshot.node.NodeType,
		revision:   revision,
		projection: snapshot.projectionID,
		name:       boundedSearchName(snapshot.node.Name),
	}
	page, err = contentPage(ctx, render.Text, identity, access, position)
	if err != nil {
		return node.ContentPage{}, contentFailure(
			ctx,
			"search.content.page_invalid",
			"encode content page",
			request.NodeID,
			err,
		)
	}

	page.Diagnostics = render.Diagnostics

	return page, nil
}
