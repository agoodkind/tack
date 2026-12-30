package datagen

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

func searchDefinition(orgID uuid.UUID, name string, include bool, order int) *node.PropertyDef {
	return &node.PropertyDef{
		ID:                     uuid.Must(uuid.NewV7()),
		OrgID:                  orgID,
		Name:                   name,
		Type:                   node.PropertyTypeText,
		AppliesToFeatures:      nil,
		Indexed:                false,
		Options:                nil,
		Required:               false,
		DefaultValue:           nil,
		DefaultReference:       nil,
		ReferenceTargetTypeKey: "",
		Search: &node.SearchProjection{
			Include: include,
			Order:   order,
			Rule: node.TextRule{
				Mode:   node.TextRuleScalar,
				Fields: nil,
				Items:  nil,
				Labels: nil,
			},
		},
	}
}

// put creates one node under the entry node through the production write
// path. That write schedules the node's search work in the same transaction.
func (f searchFixture) put(ctx context.Context, name, included, excluded string) (uuid.UUID, error) {
	props := map[string]json.RawMessage{
		f.includedKey: json.RawMessage(strconv.Quote(included)),
		f.excludedKey: json.RawMessage(strconv.Quote(excluded)),
	}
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

// identities uses the run's fixture registry and organization to resolve
// search results. Reference lookups use the run's token and entry.
func (r searchRun) identities() SearchIdentities {
	return r.fixture.identities(r.driver, r.token, r.entry)
}

// identities pairs the fixture registry with a resolver for its organization.
// The resolver calls get tools with token under entry for declared references
// and requires a unique stored name for types without a declared reference.
func (f searchFixture) identities(driver *Driver, token, entry string) SearchIdentities {
	return SearchIdentities{
		Titles:  f.titles,
		Resolve: storeResolver(f.stores, f.orgID, ReferenceResolver(driver, token, entry)),
	}
}

// edit replaces the included value of one node.
func (f searchFixture) edit(ctx context.Context, nodeID uuid.UUID, included string) error {
	if _, err := f.nodes.Update(
		ctx,
		service.UpdateInput{
			NodeID: nodeID,
			Name:   nil,
			Props: map[string]json.RawMessage{
				f.includedKey: json.RawMessage(strconv.Quote(included)),
			},
			RelationshipChanges: node.RelationshipChanges{Add: nil, Remove: nil},
			ActorID:             uuid.Nil,
		},
	); err != nil {
		return loggedError(ctx, "qa datagen: edit search node "+nodeID.String(), err)
	}
	return nil
}

// errDeleteUnfinished reports that the delete job did not delete the node
// within the request budget.
var errDeleteUnfinished = errors.New("delete job did not delete the node within the request budget")

// remove deletes one node.
func (f searchFixture) remove(ctx context.Context, nodeID uuid.UUID) error {
	result, err := f.nodes.Delete(ctx, nodeID, uuid.Nil)
	if err != nil {
		return loggedError(ctx, "qa datagen: delete search node "+nodeID.String(), err)
	}
	if result.State != node.SubtreeDeleteFinished {
		return loggedError(
			ctx,
			"qa datagen: delete search node "+nodeID.String(),
			errDeleteUnfinished,
		)
	}
	return nil
}
