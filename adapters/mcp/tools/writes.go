package tools

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"goodkind.io/tack/core/domain/node"
)

// maxConfirmationNameBytes limits confirmation names, including comment
// bodies.
const maxConfirmationNameBytes = 120

const (
	truncatedNameSuffix = "…"
	// maxConfirmationBytes sets the TACK-508 byte limit, and maxChangeLines
	// limits the number of change lines. The renderer drops change lines to
	// meet the byte limit.
	maxConfirmationBytes = 1024
	maxChangeLines       = 4
)

// renderWriteConfirmation renders node identity and changes within the
// byte limit. A More line reports omitted changes and the tool for reading
// the full node. Nodes without distinct references use a shortened name in
// the heading.
func renderWriteConfirmation(
	render *renderCtx,
	verb string,
	view *node.View,
	changes fieldChanges,
) (string, error) {
	nodeType := strings.ToLower(view.NodeType)
	reference := identifierFor(view, render)
	fields := make([]markdownField, 0, confirmationFields)
	var heading string
	if reference == "" || reference == view.Name {
		heading = fmt.Sprintf("%s %s: %s", verb, nodeType, truncateName(view.Name))
	} else {
		heading = fmt.Sprintf("%s %s `%s`", verb, nodeType, reference)
		fields = append(
			fields,
			markdownCodeFieldValue("Reference", reference),
			markdownFieldValue("Name", truncateName(view.Name)),
		)
	}

	fields = append(fields, markdownCodeFieldValue("Type", view.NodeType))
	rawID := markdownCodeFieldValue("Raw id", view.ID.String())
	shown := len(changes.Shown)

	for {
		hidden := moreChangesField(render, view, changes.Total-shown)
		text, err := renderConfirmationFields(heading, fields, changes.Shown[:shown], hidden, rawID)
		if err != nil {
			return "", err
		}

		if len(text) <= maxConfirmationBytes || shown == 0 {
			return text, nil
		}

		shown--
	}
}

func renderConfirmationFields(
	heading string,
	fields []markdownField,
	shown []markdownField,
	more []markdownField,
	rawID markdownField,
) (string, error) {
	all := make([]markdownField, 0, len(fields)+len(shown)+len(more)+1)
	all = append(all, fields...)
	all = append(all, shown...)
	all = append(all, more...)
	all = append(all, rawID)

	return executeMarkdownTemplate("node.md.tmpl", nodeTemplateData{Heading: heading, Fields: all})
}

func moreChangesField(render *renderCtx, view *node.View, hidden int) []markdownField {
	if hidden <= 0 {
		return nil
	}

	slug := strings.ToLower(view.NodeType)
	if nodeType := render.typeIndex[view.NodeType]; nodeType != nil {
		slug = strings.ToLower(nodeType.Slug)
	}

	noun := "fields"
	if hidden == 1 {
		noun = "field"
	}

	value := fmt.Sprintf(
		"the request covered %d more %s, and `tack_get_%s` returns the full node",
		hidden,
		noun,
		slug,
	)

	return []markdownField{
		{
			Label: "More",
			Value: value,
			Whole: false,
		},
	}
}

// truncateName folds name onto one heading line and shortens it to
// maxConfirmationNameBytes on a rune boundary.
func truncateName(name string) string {
	return shortenText(name, maxConfirmationNameBytes)
}

// shortenText folds whitespace into single spaces and retains at most
// limit bytes on a UTF-8 character boundary. It adds an ellipsis when it
// shortens the text.
func shortenText(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= limit {
		return text
	}

	keep := limit
	for keep > 0 && !utf8.RuneStart(text[keep]) {
		keep--
	}

	return text[:keep] + truncatedNameSuffix
}

// shortenTextStart folds whitespace into single spaces and keeps at most
// the last limit bytes on a UTF-8 character boundary. It puts an ellipsis
// first when it shortens the text.
func shortenTextStart(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= limit {
		return text
	}

	keep := len(text) - limit
	for keep < len(text) && !utf8.RuneStart(text[keep]) {
		keep++
	}

	return truncatedNameSuffix + text[keep:]
}
