package datagen

import (
	"context"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

const (
	// searchMixedMetadataLabel is the prefix of each excluded property definition name.
	searchMixedMetadataLabel = "pm"
	// searchMixedDestinationLabel is the prefix of each destination project identifier.
	searchMixedDestinationLabel = "d"
)

// searchMixedChangeKind distinguishes a metadata change from an issue move.
// Either kind replaces one scheduled create, edit, or delete.
type searchMixedChangeKind int

const (
	searchMixedMetadataChange searchMixedChangeKind = iota + 1
	searchMixedMoveChange
)

// searchMixedChanges stores the state of metadata changes and moves for one run.
type searchMixedChanges struct {
	// definitions stores property definitions in change order for the first tenant's organization.
	// Setup excludes their values from search.
	definitions []*node.PropertyDef
	// changed counts the definitions that metadata changes have used. Only the write loop goroutine
	// reads and writes it.
	changed int
	// destinations stores one destination project per tenant in tenant order.
	destinations []searchMixedDestination
	// nodes is the service.NodeService that moves issues.
	nodes *service.NodeService
}

// searchMixedDestination identifies a project in a second workspace of one tenant's organization.
type searchMixedDestination struct {
	entry     string
	projectID uuid.UUID
}

// searchMixedCheck tracks a committed metadata change or move that the prober has not verified.
// marker is the property value for a metadata change or the issue marker for a move.
type searchMixedCheck struct {
	node   *searchMixedNode
	marker string
}

// prepareChanges returns immediately when both requested counts are 0. Otherwise, it enables
// search work on the FoundationDB stores and stores one text property definition per metadata
// change in the first tenant's organization with Search.Include set to false. For requested
// moves, it builds the node service and creates one destination project per tenant.
func (m *searchMixed) prepareChanges(ctx context.Context, identities Identities) error {
	if m.options.MetadataWrites == 0 && m.options.Moves == 0 {
		return nil
	}
	m.stores.EnableSearchWork()
	orgID := m.tenants[0].workspace.OrgID
	for range m.options.MetadataWrites {
		definition := searchDefinition(orgID, opaqueKey(searchMixedMetadataLabel), false, 0)
		if err := m.stores.PropertyDefs.Set(ctx, definition); err != nil {
			return loggedError(
				ctx,
				"qa datagen search-mixed: the command could not store property definition "+definition.Name,
				err,
			)
		}
		m.changes.definitions = append(m.changes.definitions, definition)
	}
	if m.options.Moves == 0 {
		return nil
	}
	stores := m.stores
	nodes, err := service.NewNodeService(
		stores.Nodes,
		stores.Views,
		stores.NodeTypes,
		stores.PropertyDefs,
		stores.Relationships,
		stores.NodeDeleter,
		m.members,
		stores.Relationships,
	)
	if err != nil {
		return loggedError(
			ctx,
			"qa datagen search-mixed: the command could not build the node service for moves",
			err,
		)
	}
	m.changes.nodes = nodes
	for index, tenant := range m.tenants {
		destination, err := m.createDestination(ctx, index, identities, tenant)
		if err != nil {
			return err
		}
		m.changes.destinations = append(m.changes.destinations, destination)
	}
	return nil
}
