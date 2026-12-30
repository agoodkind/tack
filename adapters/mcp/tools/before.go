package tools

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// storedValue reads the name or property value from view and reports its
// presence. It treats a nil view, a missing property, empty JSON, and JSON
// null as absent.
func (changes writeChanges) storedValue(view *node.View, key string) (json.RawMessage, bool) {
	if view == nil {
		return nil, false
	}

	if key == nameFieldKey && changes.Name != nil {
		return mustRawString(view.Name), true
	}

	raw, ok := view.Props[key]
	if !ok || isAbsentJSON(raw) {
		return nil, false
	}

	return raw, true
}

// display prints a reference value as the target reference when the caller
// may see the target; otherwise, it prints the raw id. It shortens long
// references from the start to keep the target name visible. It prints an
// empty string as two double quotes in a Markdown code span.
func (changes writeChanges) display(rc *renderCtx, key string, raw json.RawMessage) string {
	text := scalarOrCompactJSON(raw)
	_, isReference := changes.ReferenceKeys[key]
	if isReference {
		text = changes.referenceText(rc, text)
	}

	text = strings.ReplaceAll(text, "`", "'")
	if isReference {
		text = shortenTextStart(text, maxChangeValueBytes)
	} else {
		text = shortenText(text, maxChangeValueBytes)
	}

	if text == "" {
		return emptyStringText
	}

	return markdownCodeValue(text)
}

// referenceText reads each target at most once per confirmation. It uses
// its own map instead of rc.cache because nodeSummaryInOrg checks
// organization access, while rc.cache entries from other callers skip that
// check.
func (changes writeChanges) referenceText(render *renderCtx, text string) string {
	targetID, err := uuid.Parse(text)
	if err != nil {
		return text
	}

	if identifier, read := changes.targets[targetID]; read {
		return identifier
	}

	identifier, _ := render.nodeSummaryInOrg(targetID, changes.After.OrgID)
	if identifier == "" {
		identifier = text
	}

	changes.targets[targetID] = identifier

	return identifier
}
