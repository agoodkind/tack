package node

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"

	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// RenderSearchText renders source with the node name first, followed by
// included property values in projection order, then by definition ID.
//
// Each value ends with a newline. It omits undeclared, invalid, and
// inapplicable properties with one diagnostic each. Explicit exclusions do
// not produce diagnostics. It returns an error only for incomplete or
// duplicate definitions, malformed declared rules, a missing node type, or
// an unknown property type without a declaration.
//
//	"Alpha"
func RenderSearchText(ctx context.Context, source SearchSource) (SearchRender, error) {
	render, err := renderSearchText(source)
	if err != nil {
		wrapped := fmt.Errorf("render search text of node %s: %w", source.NodeID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.content.projection_failed",
			slog.String("err", wrapped.Error()),
			slog.String("node_id", source.NodeID.String()),
		)

		return SearchRender{}, LoggedProjectionError{Cause: wrapped}
	}

	if len(render.Diagnostics) > 0 {
		telemetry.L(ctx).InfoContext(
			ctx,
			"search.content.properties_omitted",
			slog.String("node_id", source.NodeID.String()),
			slog.Int("diagnostics", len(render.Diagnostics)),
		)
	}

	return render, nil
}

// renderedProperty contains the rendered values of one included property.
type renderedProperty struct {
	order  int
	id     uuid.UUID
	leaves []string
}

func renderSearchText(source SearchSource) (SearchRender, error) {
	if source.NodeType == nil {
		return SearchRender{}, definitionError{
			message: "the organization does not define the node type",
		}
	}

	definitions, err := indexSearchDefinitions(source.Definitions)
	if err != nil {
		return SearchRender{}, err
	}

	schema := Schema{
		OrgID:       source.OrgID,
		Types:       map[string]*Type{source.NodeType.TypeKey: source.NodeType},
		Definitions: source.Definitions,
	}
	result := schema.Interpret(source.NodeType.TypeKey, source.Properties)
	if len(result.Failures) > 0 {
		return SearchRender{}, result.Err()
	}

	render := SearchRender{
		Text:        "",
		Diagnostics: make([]PropertyDiagnostic, 0, len(result.Invalid)),
	}
	for _, issue := range result.Invalid {
		definitionID := uuid.Nil
		if definition, declared := definitions[issue.Property]; declared {
			definitionID = definition.ID
		}

		reason, message := issueDiagnosticReason(issue.Code)
		render.Diagnostics = append(
			render.Diagnostics,
			propertyDiagnostic(source, issue.Property, definitionID, reason, message),
		)
	}

	names := make([]string, 0, len(result.Valid))
	for name := range result.Valid {
		names = append(names, name)
	}

	sort.Strings(names)

	rendered := make([]renderedProperty, 0, len(names))
	for _, name := range names {
		definition := definitions[name]
		projection, err := EffectiveSearchProjection(definition)
		if err != nil {
			return SearchRender{}, err
		}

		if !projection.Include {
			continue
		}

		leaves, err := extractProjectedLeaves(source.Properties[name], projection.Rule)
		if invalid, ok := errors.AsType[invalidValueError](err); ok {
			render.Diagnostics = append(
				render.Diagnostics,
				propertyDiagnostic(
					source,
					name,
					definition.ID,
					DiagnosticInvalidValue,
					invalid.message,
				),
			)

			continue
		}

		if err != nil {
			return SearchRender{}, err
		}

		rendered = append(
			rendered,
			renderedProperty{order: projection.Order, id: definition.ID, leaves: leaves},
		)
	}

	sort.Slice(
		render.Diagnostics,
		func(i, j int) bool {
			return render.Diagnostics[i].PropertyName < render.Diagnostics[j].PropertyName
		},
	)
	render.Text = joinRenderedText(source.Name, rendered)

	return render, nil
}
