package tools

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"goodkind.io/tack/core/auth"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/domain/user"
)

// renderCtx supplies per-call dependencies for resolving references in
// Markdown output.
type renderCtx struct {
	readNode   func(uuid.UUID) (*node.View, error)
	readUser   func(uuid.UUID) (*user.User, error)
	readParent func(*node.View) *node.View
	mayViewOrg func(uuid.UUID) bool
	typeIndex  map[string]*node.Type
	cache      map[uuid.UUID]string
	// assignees maps node IDs to user IDs from assigned_to relationships.
	// loadAssignees fills the map.
	assignees map[uuid.UUID][]uuid.UUID
}

func newRenderCtxWithTypes(
	ctx context.Context,
	reader node.Reader,
	users user.Repository,
	typeIndex map[string]*node.Type,
) *renderCtx {
	render := &renderCtx{
		readNode:   nil,
		readUser:   nil,
		readParent: nil,
		mayViewOrg: func(orgID uuid.UUID) bool { return callerMayViewOrg(ctx, orgID) },
		typeIndex:  typeIndex,
		cache:      map[uuid.UUID]string{},
		assignees:  map[uuid.UUID][]uuid.UUID{},
	}
	if reader != nil {
		render.readNode = func(id uuid.UUID) (*node.View, error) { return reader.Get(ctx, id) }
		render.readParent = func(view *node.View) *node.View {
			return renderParent(ctx, reader, view)
		}
	}

	if users != nil {
		render.readUser = func(id uuid.UUID) (*user.User, error) { return users.GetByID(ctx, id) }
	}

	return render
}

func (rc *renderCtx) nodeIdentifier(nodeID uuid.UUID) string {
	if nodeID == uuid.Nil {
		return ""
	}

	if cached, ok := rc.cache[nodeID]; ok {
		return cached
	}

	view, err := rc.readNode(nodeID)
	if err != nil || view == nil {
		rc.cache[nodeID] = ""

		return ""
	}

	out := identifierFor(view, rc)
	rc.cache[nodeID] = out

	return out
}

func (rc *renderCtx) nodeSummary(nodeID uuid.UUID) (string, string, string) {
	if nodeID == uuid.Nil || rc == nil || rc.readNode == nil {
		return "", "", ""
	}

	view, err := rc.readNode(nodeID)
	if err != nil || view == nil {
		return "", "", ""
	}

	ident := identifierFor(view, rc)
	rc.cache[nodeID] = ident

	return ident, view.Name, view.NodeType
}

// nodeSummaryInOrg reveals a node's identity only when the caller may see
// it: the node lies in the given org, or in one of the caller's own orgs.
// A cross-org relationship endpoint outside both renders as its bare UUID
// upstream, so an edge created by a dual-org member never leaks the
// foreign node's name to a single-org caller.
func (rc *renderCtx) nodeSummaryInOrg(nodeID uuid.UUID, orgID uuid.UUID) (string, string) {
	if nodeID == uuid.Nil || rc == nil || rc.readNode == nil {
		return "", ""
	}

	view, err := rc.readNode(nodeID)
	if err != nil || view == nil {
		return "", ""
	}

	if view.OrgID != orgID && !rc.mayViewOrg(view.OrgID) {
		return "", ""
	}

	ident := identifierFor(view, rc)
	rc.cache[nodeID] = ident

	return ident, view.Name
}

// callerMayViewOrg reports whether the request's membership set names
// orgID. Absent a set, nothing is assumed.
func callerMayViewOrg(ctx context.Context, orgID uuid.UUID) bool {
	orgIDs, ok := auth.OrgMembership(ctx)
	if !ok {
		return false
	}

	return slices.Contains(orgIDs, orgID)
}

func identifierFor(view *node.View, render *renderCtx) string {
	if view == nil {
		return ""
	}

	if render != nil {
		if ident := render.referenceIdentifierFor(view); ident != "" {
			return ident
		}
	}

	if ident := stringProp(view, "identifier"); ident != "" {
		return ident
	}

	if slug := stringProp(view, "slug"); slug != "" {
		return slug
	}

	return view.Name
}

func (rc *renderCtx) userDisplay(nodeID uuid.UUID) string {
	if nodeID == uuid.Nil {
		return ""
	}

	if cached, ok := rc.cache[nodeID]; ok {
		return cached
	}

	if rc.readUser == nil {
		rc.cache[nodeID] = ""

		return ""
	}

	user, err := rc.readUser(nodeID)
	if err != nil || user == nil {
		rc.cache[nodeID] = ""

		return ""
	}

	out := user.DisplayName
	if out == "" {
		out = user.Email
	}

	rc.cache[nodeID] = out

	return out
}
