package tools

import (
	"strings"
	"testing"
)

func TestMarkdownTemplateFailureRejectsToolResponse(t *testing.T) {
	t.Parallel()

	body, err := executeMarkdownTemplate("node.md.tmpl", collectionTemplateData{Heading: "partial"})
	result := markdownResponse(t.Context(), body, "", err)
	if !result.IsError || body != "" || err == nil ||
		!strings.Contains(err.Error(), "node.md.tmpl") {
		t.Fatalf("template failure returned body %q, error %v and result %+v", body, err, result)
	}
}
