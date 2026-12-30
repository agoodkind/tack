package tools

import (
	"fmt"
	"strconv"
	"strings"

	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/domain/user"
)

// lineBreakReplacer replaces line breaks with spaces to prevent node text
// from creating extra Markdown items.
var lineBreakReplacer = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

func renderList(rc *renderCtx, kind string, views []*node.View) (string, error) {
	items := make([]markdownItem, 0, len(views))
	for _, view := range views {
		items = append(items, nodeListItem(rc, view))
	}

	data := collectionTemplateData{
		Heading: titleText(kind),
		Count:   len(views),
		Noun:    kind,
		Items:   items,

		NextCursor: "",
	}

	return executeMarkdownTemplate("collection.md.tmpl", data)
}

func renderWorkspaceDescribe(
	render *renderCtx,
	workspace *node.View,
	types []nodeTypeSummary,
) (string, error) {
	items := make([]markdownItem, 0, len(types))
	for _, nodeType := range types {
		fields := []markdownField{
			markdownFieldValue("Name", nodeType.Name),
			markdownCodeFieldValue("List token", nodeType.PluralSlug),
		}
		if len(nodeType.Features) > 0 {
			fields = append(fields, markdownFieldValue("Features", codeList(nodeType.Features)))
		}

		if ref := referenceSummary(nodeType.Reference); ref != "" {
			fields = append(fields, markdownCodeFieldValue("Reference", ref))
		}

		fields = append(fields, markdownFieldValue("Direct children", childCountText(nodeType)))
		items = append(
			items,
			markdownItem{Title: "Tool token " + markdownCodeValue(nodeType.Slug), Fields: fields},
		)
	}

	body, err := renderNode(render, workspace)
	if err != nil {
		return "", err
	}

	data := workspaceDescribeTemplateData{Node: body, NodeTypes: items}

	return executeMarkdownTemplate("workspace_describe.md.tmpl", data)
}

// childCountText prints a type's direct child count, with a trailing plus
// when the count stopped at one page.
func childCountText(nodeType nodeTypeSummary) string {
	if nodeType.ChildCountMore {
		return fmt.Sprintf("%d+", nodeType.ChildCount)
	}

	return strconv.Itoa(nodeType.ChildCount)
}

func renderMembers(users []*user.User) (string, error) {
	items := make([]markdownItem, 0, len(users))
	for _, user := range users {
		name := user.DisplayName
		if name == "" {
			name = user.Email
		}

		fields := []markdownField{
			markdownCodeFieldValue("Operational user id", user.ID.String()),
			markdownFieldValue("Email", user.Email),
		}
		items = append(items, markdownItem{Title: name, Fields: fields})
	}

	data := collectionTemplateData{
		Heading: "Members",
		Count:   len(users),
		Noun:    "members",
		Items:   items,

		NextCursor: "",
	}

	return executeMarkdownTemplate("collection.md.tmpl", data)
}

func renderRelationships(
	render *renderCtx,
	direction string,
	rels []*node.Relationship,
	otherIsTarget bool,
) (string, error) {
	items := make([]markdownItem, 0, len(rels))
	label := "Source"
	if otherIsTarget {
		label = "Target"
	}

	for _, rel := range rels {
		items = append(items, relationshipListItem(render, rel, label, otherIsTarget))
	}

	data := collectionTemplateData{
		Heading: titleText(direction) + " relationships",
		Count:   len(rels),
		Noun:    "relationships",
		Items:   items,

		NextCursor: "",
	}

	return executeMarkdownTemplate("collection.md.tmpl", data)
}

func nodeListItem(render *renderCtx, view *node.View) markdownItem {
	ident := identifierFor(view, render)
	nodeType := markdownCodeFieldValue("Type", view.NodeType)
	// Callers use the node type key in the node_type argument and tool names.
	// A shortened key does not identify a type.
	nodeType.Whole = true
	fields := []markdownField{nodeType}
	// nodeListItem includes the Name field only when the title differs from
	// the node name.
	if ident == "" {
		ident = view.Name
	} else if ident != view.Name {
		fields = append([]markdownField{markdownFieldValue("Name", view.Name)}, fields...)
	}

	if state := render.nodeIdentifier(uuidProp(view, "state_id")); state != "" {
		fields = append(fields, markdownCodeFieldValue("State", state))
	}

	if priority := stringProp(view, "priority"); priority != "" {
		fields = append(fields, markdownCodeFieldValue("Priority", priority))
	}

	fields = appendNestedAssigned(fields, render, view)
	for index := range fields {
		fields[index].Value = lineBreakReplacer.Replace(fields[index].Value)
	}

	return markdownItem{Title: markdownCodeValue(lineBreakReplacer.Replace(ident)), Fields: fields}
}

func relationshipListItem(
	render *renderCtx,
	rel *node.Relationship,
	label string,
	otherIsTarget bool,
) markdownItem {
	otherID := rel.SourceID
	if otherIsTarget {
		otherID = rel.TargetID
	}

	ident, name := render.nodeSummaryInOrg(otherID, rel.OrgID)
	if ident == "" {
		ident = otherID.String()
	}

	fields := []markdownField{markdownCodeFieldValue(label, ident)}
	if name != "" {
		fields = append(fields, markdownFieldValue(label+" name", name))
	}

	return markdownItem{Title: markdownCodeValue(rel.RelationType), Fields: fields}
}
