package tools

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

const (
	changeLabelChanged   = "Changed"
	changeLabelSet       = "Set"
	changeLabelRemoved   = "Removed"
	changeLabelUnchanged = "Unchanged"
	// maxChangeValueBytes limits the text retained for each value in a change
	// line before shortenText adds an ellipsis.
	maxChangeValueBytes = 40
	nameFieldKey        = "name"
	// emptyStringText represents an empty string as two double quotes
	// in a Markdown code span.
	emptyStringText = "`\"\"`"
)

// builtinReferenceKeys lists the built-in property keys that identify
// reference targets.
var builtinReferenceKeys = []string{scopeIDField}

// writeChanges stores the requested fields and the node before and after a
// write. Before is nil for a create.
type writeChanges struct {
	Before        *node.View
	After         *node.View
	Name          *string
	Props         map[string]json.RawMessage
	ReferenceKeys map[string]struct{}
	targets       map[uuid.UUID]string
}

// fieldChanges stores up to maxChangeLines fields to print and the total
// count of requested fields.
type fieldChanges struct {
	Shown []markdownField
	Total int
}

// referenceKeysOf returns the built-in reference keys and the property
// keys that defs declare as references.
func referenceKeysOf(defs []*node.PropertyDef) map[string]struct{} {
	keys := make(map[string]struct{}, len(defs)+len(builtinReferenceKeys))
	for _, key := range builtinReferenceKeys {
		keys[key] = struct{}{}
	}

	for _, def := range defs {
		if def.ReferenceTargetTypeKey != "" {
			keys[def.Name] = struct{}{}
		}
	}

	return keys
}

// describeFieldChanges sorts requested keys, formats only the first
// maxChangeLines, and counts all requested keys. It reads each reference
// target it formats. It includes the name key only on update because
// create already prints the name.
func describeFieldChanges(render *renderCtx, changes writeChanges) fieldChanges {
	fieldKeys := make([]string, 0, len(changes.Props)+1)
	if changes.Name != nil && changes.Before != nil {
		fieldKeys = append(fieldKeys, nameFieldKey)
	}

	for key := range changes.Props {
		fieldKeys = append(fieldKeys, key)
	}

	sort.Strings(fieldKeys)
	changes.targets = map[uuid.UUID]string{}

	shown := make([]markdownField, 0, maxChangeLines)
	for _, key := range fieldKeys[:min(len(fieldKeys), maxChangeLines)] {
		shown = append(shown, describeFieldChange(render, changes, key))
	}

	return fieldChanges{Shown: shown, Total: len(fieldKeys)}
}

func describeFieldChange(render *renderCtx, changes writeChanges, key string) markdownField {
	before, hadBefore := changes.storedValue(changes.Before, key)
	after, hasAfter := changes.storedValue(changes.After, key)
	field := markdownCodeValue(key)
	switch {
	case !hadBefore && !hasAfter:
		return markdownField{
			Label: changeLabelUnchanged,
			Value: field + " is not set",
			Whole: false,
		}
	case !hadBefore:
		return markdownField{
			Label: changeLabelSet,
			Value: fmt.Sprintf("%s to %s", field, changes.display(render, key, after)),

			Whole: false,
		}
	case !hasAfter:
		return markdownField{
			Label: changeLabelRemoved,
			Value: fmt.Sprintf("%s (was %s)", field, changes.display(render, key, before)),

			Whole: false,
		}
	case sameJSON(before, after):
		return markdownField{
			Label: changeLabelUnchanged,
			Value: fmt.Sprintf("%s is %s", field, changes.display(render, key, after)),

			Whole: false,
		}
	default:
		return markdownField{
			Label: changeLabelChanged,
			Value: fmt.Sprintf(
				"%s from %s to %s",
				field,
				changes.display(render, key, before),
				changes.display(render, key, after),
			),

			Whole: false,
		}
	}
}
