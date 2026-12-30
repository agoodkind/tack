package node

import (
	"fmt"
	"strings"
)

// defaultSearchOrder places default projections after all declared orders.
// Definition IDs order the default projections.
const defaultSearchOrder = 1 << 20

// EffectiveSearchProjection returns the declared projection when the
// definition has one.
//
// Otherwise, it returns a default projection. A definition with a nonempty
// ReferenceTargetTypeKey does not render. Its value is a node reference. For
// other definitions, text, URL, number, date, and timestamp render as
// scalars. Select renders the option label. Multi-select renders each item's
// label. Checkbox and UUID do not render. EffectiveSearchProjection returns
// an error for an unknown type without a declaration.
//
//	Effect: The renderer uses the declared projection.
func EffectiveSearchProjection(definition *PropertyDef) (SearchProjection, error) {
	if definition.Search != nil {
		return *definition.Search, nil
	}

	scalar := TextRule{Mode: TextRuleScalar, Fields: nil, Items: nil, Labels: nil}
	labels := TextRule{
		Mode:   TextRuleLabels,
		Fields: nil,
		Items:  nil,
		Labels: optionLabels(definition.Options),
	}
	if definition.ReferenceTargetTypeKey != "" {
		return SearchProjection{Include: false, Order: defaultSearchOrder, Rule: scalar}, nil
	}

	switch definition.Type {
	case PropertyTypeText,
		PropertyTypeURL,
		PropertyTypeNumber,
		PropertyTypeDate,
		PropertyTypeTimestamp:
		return SearchProjection{Include: true, Order: defaultSearchOrder, Rule: scalar}, nil
	case PropertyTypeSelect:
		return SearchProjection{Include: true, Order: defaultSearchOrder, Rule: labels}, nil
	case PropertyTypeMultiSelect:
		items := TextRule{Mode: TextRuleItems, Fields: nil, Items: &labels, Labels: nil}

		return SearchProjection{Include: true, Order: defaultSearchOrder, Rule: items}, nil
	case PropertyTypeCheckbox, PropertyTypeUUID:
		return SearchProjection{Include: false, Order: defaultSearchOrder, Rule: scalar}, nil
	default:
		return SearchProjection{}, definitionError{
			message: fmt.Sprintf(
				"property definition %s uses unknown type %q without a search declaration",
				definition.ID,
				definition.Type,
			),
		}
	}
}

// optionLabels maps each option key to its label. An option without a label
// uses its key.
func optionLabels(options []EnumOption) map[string]string {
	labels := make(map[string]string, len(options))
	for _, option := range options {
		label := option.Label
		if strings.TrimSpace(label) == "" {
			label = option.Key
		}

		labels[option.Key] = label
	}

	return labels
}
