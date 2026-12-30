package tools

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

func renderNode(render *renderCtx, view *node.View) (string, error) {
	if view == nil {
		return executeMarkdownTemplate(
			"node.md.tmpl",
			nodeTemplateData{
				Heading: "Node not found",
				Fields:  nil,
			},
		)
	}

	ident := identifierFor(view, render)
	heading := view.Name
	if ident != "" && ident != view.Name {
		heading = fmt.Sprintf("`%s`: %s", ident, view.Name)
	}

	fields := nodeFields(render, view)

	return executeMarkdownTemplate(
		"node.md.tmpl",
		nodeTemplateData{Heading: heading, Fields: fields},
	)
}

// renderDeletedNode renders the delete confirmation. result counts the
// deleted nodes, the root included once it is gone, and the children moved
// to the root's parent, and states whether the delete job finished within
// the request.
func renderDeletedNode(
	rc *renderCtx,
	view *node.View,
	deletedAt time.Time,
	result service.DeleteResult,
) (string, error) {
	ident := identifierFor(view, rc)
	nodeType := strings.ToLower(view.NodeType)
	if ident == "" {
		ident = view.Name
	}

	fields := []markdownField{
		markdownCodeFieldValue("Reference", ident),
		markdownCodeFieldValue("Type", view.NodeType),
		markdownFieldValue("Deleted at", formatDisplayTime(deletedAt)),
		markdownFieldValue("Deleted nodes", strconv.Itoa(result.Deleted)),
		markdownFieldValue("Moved nodes", strconv.Itoa(result.Moved)),
		markdownCodeFieldValue("Delete job", result.JobID.String()),
		markdownFieldValue("Delete state", string(result.State)),
	}
	heading := fmt.Sprintf("Deleted %s `%s`", nodeType, ident)
	if result.State != node.SubtreeDeleteFinished {
		heading = fmt.Sprintf(
			"Deleting %s `%s` and its descendants in the background",
			nodeType,
			ident,
		)
	}

	return executeMarkdownTemplate(
		"node.md.tmpl",
		nodeTemplateData{Heading: heading, Fields: fields},
	)
}

func nodeFields(render *renderCtx, view *node.View) []markdownField {
	fields := make([]markdownField, 0, len(view.Props)+baseNodeFields)
	fields = appendRefField(fields, render, "Scope", uuidProp(view, scopeIDField))
	if parent := render.parent(view); parent != nil {
		fields = appendRefField(fields, render, "Parent", parent.ID)
	}

	fields = appendRefField(fields, render, "State", uuidProp(view, "state_id"))
	for _, key := range sortedScalarPropKeys(view) {
		value := propAsString(view.Props[key])
		if value != "" {
			fields = append(fields, markdownFieldValue(humanLabel(key), value))
		}
	}

	fields = appendAssignees(fields, render, view)
	fields = appendUserField(fields, render, "Created", view.CreatedAt, view.CreatedBy)
	fields = appendUserField(fields, render, "Updated", view.UpdatedAt, view.UpdatedBy)
	fields = append(fields, markdownCodeFieldValue("Raw id", view.ID.String()))

	return fields
}

func appendRefField(
	fields []markdownField,
	render *renderCtx,
	label string,
	nodeID uuid.UUID,
) []markdownField {
	if nodeID == uuid.Nil || render == nil || render.readNode == nil {
		return fields
	}

	ident, _, nodeType := render.nodeSummary(nodeID)
	if ident == "" {
		return append(fields, markdownFieldValue(label, fmt.Sprintf("missing `%s`", nodeID)))
	}

	return append(fields, markdownFieldValue(label, fmt.Sprintf("`%s` (`%s`)", ident, nodeType)))
}

func appendUserField(
	fields []markdownField,
	render *renderCtx,
	label string,
	t time.Time,
	actor uuid.UUID,
) []markdownField {
	stamp := formatDisplayTime(t)
	if stamp == "" {
		return fields
	}

	name := ""
	if render != nil {
		name = render.userDisplay(actor)
	}

	if name != "" {
		return append(fields, markdownFieldValue(label, fmt.Sprintf("%s by %s", stamp, name)))
	}

	return append(fields, markdownFieldValue(label, stamp))
}
