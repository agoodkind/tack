package datagen

import (
	"context"
	"fmt"
	"strings"
)

// checkConfirmation checks the byte limit and requires at least one matching
// line prefix from each group.
func checkConfirmation(
	ctx context.Context,
	issueReference string,
	result Result,
	wanted ...[]string,
) error {
	operation := "qa datagen: check update confirmation for " + issueReference
	text := result.Text()
	if len(text) > maxWriteConfirmationBytes {
		return loggedError(
			ctx,
			operation,
			fmt.Errorf(
				"the confirmation is %d bytes, above the %d-byte limit: %s",
				len(text),
				maxWriteConfirmationBytes,
				text,
			),
		)
	}
	for _, prefixes := range wanted {
		if !containsAnyLine(text, prefixes) {
			return loggedError(
				ctx,
				operation,
				fmt.Errorf(
					"the confirmation does not include a line starting with any of %q: %s",
					prefixes,
					text,
				),
			)
		}
	}
	return nil
}

func containsAnyLine(text string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.Contains(text, "\n"+prefix) {
			return true
		}
	}
	return false
}
