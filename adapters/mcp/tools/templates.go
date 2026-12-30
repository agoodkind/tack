package tools

import (
	"bytes"
	"embed"
	"fmt"
	"log/slog"
	"strings"
	"text/template"
)

//go:embed templates/*.md.tmpl
var markdownTemplateFS embed.FS

var markdownTemplates = template.Must(
	template.New("").ParseFS(markdownTemplateFS, "templates/*.md.tmpl"),
)

type markdownField struct {
	Label string
	Value string
	// Whole prevents fitItemToBudget from shortening Value.
	Whole bool
}

type markdownItem struct {
	Title  string
	Fields []markdownField
}

type nodeTemplateData struct {
	Heading string
	Fields  []markdownField
}

type collectionTemplateData struct {
	Heading string
	Count   int
	Noun    string
	Items   []markdownItem
	// NextCursor resumes a paged list; empty on the last page and for
	// collections that are not paged.
	NextCursor string
}

type rawJSONTemplateData struct {
	Heading string
	Intro   string
	Body    string
}

type workspaceDescribeTemplateData struct {
	Node      string
	NodeTypes []markdownItem
}

type markdownData interface {
	nodeTemplateData | collectionTemplateData | rawJSONTemplateData |
		workspaceDescribeTemplateData | gettingStartedTemplateData
}

func executeMarkdownTemplate[T markdownData](name string, data T) (string, error) {
	var buf bytes.Buffer
	if err := markdownTemplates.ExecuteTemplate(&buf, name, data); err != nil {
		slog.Error("mcp.template_failed", slog.String("template", name), slog.Any("err", err))

		return "", fmt.Errorf("render markdown template %s: %w", name, err)
	}

	return strings.TrimRight(buf.String(), "\n") + "\n", nil
}

func markdownValue(value string) string {
	if value == "" {
		return "-"
	}

	return value
}

func markdownCodeValue(value string) string {
	if value == "" {
		return "-"
	}

	return fmt.Sprintf("`%s`", value)
}

func markdownFieldValue(label string, value string) markdownField {
	return markdownField{
		Label: label,
		Value: markdownValue(value),
		Whole: false,
	}
}

func markdownCodeFieldValue(label string, value string) markdownField {
	return markdownField{
		Label: label,
		Value: markdownCodeValue(value),
		Whole: false,
	}
}
