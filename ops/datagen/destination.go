package datagen

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// createDestination finds another workspace in the tenant's organization and records its entry
// node's title. It creates a project through a public tack_create_project call and records the
// project's title. It returns the workspace slug and project ID, or an error if the organization
// has one workspace.
func (m *searchMixed) createDestination(
	ctx context.Context,
	index int,
	identities Identities,
	tenant *searchMixedTenant,
) (searchMixedDestination, error) {
	none := searchMixedDestination{entry: "", projectID: uuid.Nil}
	slug := ""
	for _, workspace := range identities.Workspaces {
		if workspace.OrgID == tenant.workspace.OrgID && workspace.Slug != tenant.entry() {
			slug = workspace.Slug
			break
		}
	}
	if slug == "" {
		return none, fmt.Errorf(
			"qa datagen search-mixed: organization %s has one workspace, and moves require a second workspace",
			tenant.workspace.OrgID,
		)
	}
	if err := m.registerEntry(ctx, tenant.workspace.OrgID, slug); err != nil {
		return none, err
	}
	properties := newProperties()
	properties.setString("identifier", strings.ToUpper(opaqueKey(searchMixedDestinationLabel)))
	result, err := m.driver(index).Call(
		ctx,
		tenant.token(),
		"tack_create_project",
		ToolArguments{
			WorkspaceReference: slug,
			ProjectReference:   "",
			IssueReference:     "",
			Name:               "Search mixed moves " + m.runKey,
			Properties:         properties,
			NodeID:             "",
			Query:              "",
			NodeType:           "",
			Direction:          "",
			SourceID:           "",
			RelationType:       "",
			TargetID:           "",
		},
	)
	if err != nil {
		return none, loggedError(
			ctx,
			"qa datagen search-mixed: the command could not create a destination project in "+slug,
			err,
		)
	}
	if err := m.registerCreated(ctx, result); err != nil {
		return none, err
	}
	projectID, err := uuid.Parse(result.RawID())
	if err != nil {
		return none, loggedError(
			ctx,
			"qa datagen search-mixed: the command could not parse the destination project ID in "+slug,
			err,
		)
	}
	return searchMixedDestination{entry: slug, projectID: projectID}, nil
}

// searchMixedChangeSlots assigns metadata changes and moves to write indexes.
// For total = metadata+moves, position p uses write index (2p+1)*planned/(2*total).
// While both kinds remain, even positions use metadata changes and odd positions use moves.
// After one kind runs out, every remaining position uses the other kind.
func searchMixedChangeSlots(planned, metadata, moves int) map[int]searchMixedChangeKind {
	total := metadata + moves
	slots := make(map[int]searchMixedChangeKind, total)
	for position := range total {
		index := (2*position + 1) * planned / (2 * total)
		if metadata > 0 && (position%2 == 0 || moves == 0) {
			slots[index] = searchMixedMetadataChange
			metadata--
			continue
		}
		slots[index] = searchMixedMoveChange
		moves--
	}
	return slots
}

// writeChange runs one metadata change or move. It returns false if an issue is not available.
func (m *searchMixed) writeChange(ctx context.Context, kind searchMixedChangeKind) bool {
	if kind == searchMixedMetadataChange {
		return m.changeMetadata(ctx)
	}
	return m.moveIssue(ctx)
}

// pinNode locks the node mutex and selects the first node that match accepts and the prober
// has already found for its marker. If it cannot find one, it selects the first matching node.
// It removes that node from selection for later edits, deletes, metadata changes, and moves.
// It returns the node and its current marker, or nil and "" if it cannot find a matching node.
func (m *searchMixed) pinNode(match func(*searchMixedNode) bool) (*searchMixedNode, string) {
	m.nodeMutex.Lock()
	defer m.nodeMutex.Unlock()
	position := -1
	for index, candidate := range m.nodes {
		if !match(candidate) {
			continue
		}
		if candidate.settled {
			position = index
			break
		}
		if position < 0 {
			position = index
		}
	}
	if position < 0 {
		return nil, ""
	}
	pinned := m.nodes[position]
	m.nodes = slices.Delete(m.nodes, position, position+1)
	return pinned, pinned.marker
}
