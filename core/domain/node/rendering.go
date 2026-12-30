package node

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// indexSearchDefinitions maps each definition name to its definition. It
// rejects nil, unnamed, or unidentified definitions, duplicate IDs or names,
// and malformed declared projections.
func indexSearchDefinitions(definitions []*PropertyDef) (map[string]*PropertyDef, error) {
	seenIDs := make(map[uuid.UUID]struct{}, len(definitions))

	byName := make(map[string]*PropertyDef, len(definitions))
	for _, definition := range definitions {
		if definition == nil || definition.ID == uuid.Nil || definition.Name == "" {
			return nil, definitionError{message: "a property definition is incomplete"}
		}

		if _, exists := seenIDs[definition.ID]; exists {
			return nil, definitionError{
				message: fmt.Sprintf(
					"property definition %s repeats a definition ID",
					definition.ID,
				),
			}
		}

		seenIDs[definition.ID] = struct{}{}
		if _, exists := byName[definition.Name]; exists {
			return nil, definitionError{
				message: fmt.Sprintf("property name %q matches two definitions", definition.Name),
			}
		}

		byName[definition.Name] = definition
		if definition.Search == nil {
			continue
		}

		if definition.Search.Order < 0 {
			return nil, definitionError{
				message: fmt.Sprintf(
					"property definition %s has a negative search order",
					definition.ID,
				),
			}
		}

		if err := definition.Search.Rule.validate(0); err != nil {
			return nil, definitionError{
				message: fmt.Sprintf("property definition %s: %s", definition.ID, err.Error()),
			}
		}
	}

	return byName, nil
}

func propertyDiagnostic(
	source SearchSource,
	name string,
	definitionID uuid.UUID,
	reason DiagnosticReason,
	message string,
) PropertyDiagnostic {
	return PropertyDiagnostic{
		OrgID:             source.OrgID,
		NodeID:            source.NodeID,
		PropertyName:      name,
		PropertyDefID:     definitionID,
		Revision:          "",
		ProjectionVersion: "",
		Reason:            reason,
		Message:           message,
	}
}

// joinRenderedText writes the node name, then property values in projection
// order, then by definition ID. Each value ends with a newline.
func joinRenderedText(name string, rendered []renderedProperty) string {
	sort.Slice(
		rendered,
		func(i, j int) bool {
			if rendered[i].order != rendered[j].order {
				return rendered[i].order < rendered[j].order
			}

			return rendered[i].id.String() < rendered[j].id.String()
		},
	)
	var text strings.Builder
	text.WriteString(name)
	text.WriteByte('\n')

	for _, property := range rendered {
		for _, leaf := range property.leaves {
			text.WriteString(leaf)
			text.WriteByte('\n')
		}
	}

	return text.String()
}

// ErrInvalidSearchProjection reports a definition that search cannot render.
var ErrInvalidSearchProjection = errors.New("invalid search projection")

// definitionError wraps ErrInvalidSearchProjection for metadata that the
// renderer cannot interpret.
type definitionError struct{ message string }

func (e definitionError) Error() string { return e.message + ": " + ErrInvalidSearchProjection.Error() }

func (e definitionError) Unwrap() error { return ErrInvalidSearchProjection }
