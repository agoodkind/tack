package datagen

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

// listedWarning searches the warning listing for the node and property and requires
// inapplicable_property and the expected definition ID. It returns an error if the
// listing does not contain the warning or either value differs from the expected value.
func (r searchRun) listedWarning(
	ctx context.Context,
	nodeID uuid.UUID,
	definition *node.PropertyDef,
) (node.PropertyDiagnostic, error) {
	cursor := ""
	for {
		page, err := r.fixture.stores.SearchWarnings(ctx, cursor)
		if err != nil {
			return node.PropertyDiagnostic{}, loggedError(
				ctx,
				"qa datagen: list search warnings",
				err,
			)
		}
		for _, warning := range page.Warnings {
			if warning.NodeID != nodeID || warning.PropertyName != definition.Name {
				continue
			}
			if warning.Reason != node.DiagnosticInapplicable || warning.PropertyDefID != definition.ID {
				return warning, fmt.Errorf(
					"search warning for property %s on node %s has reason %s and definition %s instead of reason %s and definition %s",
					definition.Name,
					nodeID,
					warning.Reason,
					warning.PropertyDefID,
					node.DiagnosticInapplicable,
					definition.ID,
				)
			}
			return warning, nil
		}
		if page.Done {
			return node.PropertyDiagnostic{}, fmt.Errorf(
				"search warnings do not list property %s on node %s",
				definition.Name,
				nodeID,
			)
		}
		cursor = page.NextCursor
	}
}

// putProps uses the node service to create a node with properties under the
// fixture entry. It records the node's title and type for search result lookup.
func (f searchFixture) putProps(ctx context.Context, name string, props map[string]json.RawMessage) (
	uuid.UUID,
	error,
) {
	result, err := f.nodes.Create(
		ctx,
		service.CreateInput{
			ParentID:               f.entryID,
			ScopeID:                uuid.Nil,
			NodeTypeKey:            f.typeKey,
			Name:                   name,
			Props:                  props,
			Relationships:          nil,
			ActorID:                uuid.Nil,
			IdempotencyKey:         "",
			IdempotencyFingerprint: "",
			IdempotencySource:      "",
		},
	)
	if err != nil {
		return uuid.Nil, loggedError(ctx, "qa datagen: create search node "+name, err)
	}
	f.titles.Add(SearchItem{Title: name, NodeType: f.typeKey}, result.View.ID)
	return result.View.ID, nil
}
