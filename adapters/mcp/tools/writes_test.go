package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

const maxWriteConfirmationBytes = 1024

// TestWriteConfirmationPrintsLongCommentBodyOnce checks that a confirmation
// identifies a node without a reference by raw ID and prints its shortened
// name once instead of repeating the full name.
func TestWriteConfirmationPrintsLongCommentBodyOnce(t *testing.T) {
	body := "unique comment body " + strings.Repeat("y", 5*1024)
	view := &node.View{ID: uuid.Must(uuid.NewV7()), NodeType: "comment", Name: body}
	rc := newRenderCtxWithTypes(context.Background(), nil, nil, nil)

	changes := describeFieldChanges(
		rc,
		writeChanges{
			Before:        nil,
			After:         view,
			Name:          &view.Name,
			Props:         nil,
			ReferenceKeys: nil,
		},
	)

	text, renderErr := renderWriteConfirmation(rc, "Created", view, changes)
	if renderErr != nil {
		t.Fatal(renderErr)
	}

	if len(text) > maxWriteConfirmationBytes {
		t.Fatalf(
			"confirmation is %d bytes, want at most %d:\n%s",
			len(text),
			maxWriteConfirmationBytes,
			text,
		)
	}

	if strings.Count(text, "unique comment body") != 1 {
		t.Fatalf(
			"comment body printed %d times:\n%s",
			strings.Count(text, "unique comment body"),
			text,
		)
	}

	if !strings.Contains(text, "- Raw id: `"+view.ID.String()+"`") {
		t.Fatalf("confirmation lacks the raw id:\n%s", text)
	}
}
