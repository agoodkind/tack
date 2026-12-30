package node

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ReferencePartKind identifies one component of a reference key template.
type ReferencePartKind string

const (
	// ReferencePartScopeRef renders the rendered reference of the nearest
	// ancestor declaring the feature named in ReferencePart.Value.
	ReferencePartScopeRef ReferencePartKind = "scope_ref"
	// ReferencePartProperty renders the node property named in
	// ReferencePart.Value.
	ReferencePartProperty ReferencePartKind = "property"
	// ReferencePartNodeType renders the node's own TypeKey. It does not use
	// Value.
	ReferencePartNodeType ReferencePartKind = "node_type"
	// ReferencePartLiteral renders ReferencePart.Value verbatim.
	ReferencePartLiteral ReferencePartKind = "literal"
)

// ReferencePart is one component of a reference key template.
type ReferencePart struct {
	Kind ReferencePartKind `json:"kind"`
	// Value specifies the feature name, property name, or literal text that
	// Kind requires. ReferencePartNodeType ignores it.
	Value string `json:"value,omitempty"`
}

// ReferenceTemplate declares a uniqueness constraint over the string its
// Parts render. Two nodes in one org may not render the same string for the
// same template. The template marked IsPrimary is also the human-readable
// reference for its Type.
type ReferenceTemplate struct {
	// Name identifies the template within its Type and appears in the
	// storage key and in conflict errors.
	Name string `json:"name"`
	// Parts render in order.
	Parts []ReferencePart `json:"parts"`
	// IsPrimary marks the template that renders the human-readable reference.
	// At most one template per Type sets it.
	IsPrimary bool `json:"is_primary,omitempty"`
	// Generated specifies the property a value generator fills at create time.
	// An empty value requires the caller to supply every part.
	Generated string `json:"generated,omitempty"`
}

// ReferenceRenderInput supplies the values a template needs to render.
type ReferenceRenderInput struct {
	// NodeTypeKey is the current node's type key.
	NodeTypeKey string
	// Props maps property names to their JSON values.
	Props map[string]json.RawMessage
	// ScopeRefs maps a feature name to its nearest ancestor's rendered
	// reference.
	ScopeRefs map[string]string
}

// Render produces the template's string.
//
// It rejects missing part values to prevent collisions from partially
// rendered references. Errors include template and part context. The service
// logs each error with the request context.
//
//	"ABC-42"
func (t ReferenceTemplate) Render(in ReferenceRenderInput) (string, error) {
	var output strings.Builder

	for _, part := range t.Parts {
		segment, err := renderReferencePart(part, in)
		if err != nil {
			return "", validationError(fmt.Sprintf("render template %q: %s", t.Name, err.Error()))
		}

		output.WriteString(segment)
	}

	return output.String(), nil
}

// CounterKey renders every template part except the generated property.
//
// A generated sequence does not contribute digits to the key.
//
//	Effect: Two sequences under one prefix share a counter.
func (t ReferenceTemplate) CounterKey(input ReferenceRenderInput) (string, error) {
	var output strings.Builder

	for _, part := range t.Parts {
		if part.Kind == ReferencePartProperty && part.Value == t.Generated {
			continue
		}

		segment, err := renderReferencePart(part, input)
		if err != nil {
			return "", validationError(
				fmt.Sprintf("counter key for template %q: %s", t.Name, err.Error()),
			)
		}

		output.WriteString(segment)
	}

	return output.String(), nil
}

func renderReferencePart(part ReferencePart, input ReferenceRenderInput) (string, error) {
	switch part.Kind {
	case ReferencePartLiteral:
		return part.Value, nil
	case ReferencePartNodeType:
		if input.NodeTypeKey == "" {
			return "", errNodeTypePartNodeTypeKeyIsEmpty
		}

		return input.NodeTypeKey, nil
	case ReferencePartScopeRef:
		value := input.ScopeRefs[part.Value]
		if value == "" {
			return "", validationError(
				fmt.Sprintf(
					"scope reference part %q: no ancestor declaring that feature has a reference",
					part.Value,
				),
			)
		}

		return value, nil
	case ReferencePartProperty:
		value, err := referencePropertyString(input.Props[part.Value])
		if err != nil {
			return "", validationError(fmt.Sprintf("property part %q: %s", part.Value, err.Error()))
		}

		return value, nil
	default:
		return "", validationError(fmt.Sprintf("unknown reference part kind %q", part.Kind))
	}
}

// referencePropertyString renders a JSON property value as reference text.
// Numbers retain their exact JSON digits without conversion to floating
// point.
func referencePropertyString(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", errPropertyHasNoValue
	}

	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		if text == "" {
			return "", errPropertyIsAnEmptyString
		}

		return text, nil
	}

	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		return number.String(), nil
	}

	return "", validationError(
		fmt.Sprintf("property value %s is neither a string nor a number", raw),
	)
}
