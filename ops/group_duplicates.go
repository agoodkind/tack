package ops

import (
	"context"
	"fmt"
	"log/slog"
	"sort"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func findOrgDuplicateReferences(
	ctx context.Context,
	env *Env,
	orgID uuid.UUID,
) ([]DuplicateReference, error) {
	nodeTypes, err := env.Stores.NodeTypes.List(ctx, orgID)
	if err != nil {
		wrapped := fmt.Errorf("list node types for org %s: %w", orgID, err)
		env.Log.WarnContext(
			ctx,
			"reference.duplicates.types_failed",
			slog.String("org_id", orgID.String()),
			slog.String("err", wrapped.Error()),
		)

		return nil, wrapped
	}

	typeIndex := node.BuildTypeIndex(nodeTypes)
	holders := make(map[string][]uuid.UUID)
	templateNames := make(map[string]string)
	encodedValues := make(map[string]string)
	scopeCache := make(map[uuid.UUID]map[string]string)

	for _, nodeType := range nodeTypes {
		if len(nodeType.ReferenceTemplates) == 0 {
			continue
		}

		views, listErr := env.Stores.Views.List(
			ctx,
			node.ListQuery{
				OrgID:            orgID,
				NodeType:         nodeType.TypeKey,
				ByProperty:       nil,
				BySourceRelation: nil,
				ByTargetRelation: nil,
				CreatedAfter:     nil,
				CreatedBefore:    nil,
				PropFilters:      nil,
				Limit:            0,
				Cursor:           "",
			},
		)
		if listErr != nil {
			wrapped := fmt.Errorf("list %s nodes in org %s: %w", nodeType.TypeKey, orgID, listErr)
			env.Log.WarnContext(
				ctx,
				"reference.duplicates.views_failed",
				slog.String("org_id", orgID.String()),
				slog.String("node_type", nodeType.TypeKey),
				slog.String("err", wrapped.Error()),
			)

			return nil, wrapped
		}

		for _, view := range views {
			collectErr := collectRenderedReferences(
				ctx,
				env,
				orgID,
				nodeType,
				typeIndex,
				view,
				holders,
				templateNames,
				encodedValues,
				scopeCache,
			)
			if collectErr != nil {
				return nil, collectErr
			}
		}
	}

	return duplicateGroups(orgID, holders, templateNames, encodedValues), nil
}

func collectRenderedReferences(
	ctx context.Context,
	env *Env,
	orgID uuid.UUID,
	nodeType *node.Type,
	typeIndex map[string]*node.Type,
	view *node.View,
	holders map[string][]uuid.UUID,
	templateNames map[string]string,
	encodedValues map[string]string,
	scopeCache map[uuid.UUID]map[string]string,
) error {
	scopeRefs, err := scopeReferencesForView(ctx, env, orgID, typeIndex, view, scopeCache)
	if err != nil {
		return err
	}

	input := node.ReferenceRenderInput{
		NodeTypeKey: nodeType.TypeKey,
		Props:       view.Props,
		ScopeRefs:   scopeRefs,
	}
	for _, template := range nodeType.ReferenceTemplates {
		encoded, renderErr := template.Render(input)
		if renderErr != nil {
			// Log rendering failures because the report omits these nodes and
			// cannot count their duplicate references.
			env.Log.WarnContext(
				ctx,
				"reference.duplicates.render_failed",
				slog.String("org_id", orgID.String()),
				slog.String("node_type", nodeType.TypeKey),
				slog.String("node_id", view.ID.String()),
				slog.String("template", template.Name),
				slog.String("err", renderErr.Error()),
			)

			continue
		}

		group := template.Name + "\x00" + encoded
		holders[group] = append(holders[group], view.ID)
		templateNames[group] = template.Name
		encodedValues[group] = encoded
	}

	return nil
}

func duplicateGroups(
	orgID uuid.UUID,
	holders map[string][]uuid.UUID,
	templateNames map[string]string,
	encodedValues map[string]string,
) []DuplicateReference {
	duplicates := make([]DuplicateReference, 0)

	for group, nodeIDs := range holders {
		if len(nodeIDs) <= 1 {
			continue
		}

		sortedNodeIDs := append([]uuid.UUID(nil), nodeIDs...)
		sort.Slice(
			sortedNodeIDs,
			func(i, j int) bool {
				return sortedNodeIDs[i].String() < sortedNodeIDs[j].String()
			},
		)
		duplicates = append(
			duplicates,
			DuplicateReference{
				OrgID:        orgID,
				TemplateName: templateNames[group],
				Encoded:      encodedValues[group],
				NodeIDs:      sortedNodeIDs,
			},
		)
	}

	return duplicates
}
