package tools

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// ParseNodeIdentifier splits "ENG-42" into ("ENG", 42).
//
// The last hyphen separates the reference from its sequence number.
//
//	ENG-42 -> ENG, 42
func ParseNodeIdentifier(identifier string) (projectReference string, seqID int, err error) {
	idx := strings.LastIndex(identifier, "-")
	if idx <= 0 || idx == len(identifier)-1 {
		failure := fmt.Errorf(
			"invalid identifier %q: %w",
			identifier,
			errExpectedPROJECTNFormatEGENG42,
		)
		slog.Error("mcp.identifier_invalid", slog.Any("err", errors.Unwrap(failure)))

		return "", 0, failure
	}

	seq, convErr := strconv.Atoi(identifier[idx+1:])
	if convErr != nil || seq <= 0 {
		failure := fmt.Errorf(
			"invalid identifier %q: %w",
			identifier,
			errSequenceMustBeAPositiveInteger,
		)
		slog.Error("mcp.identifier_invalid", slog.Any("err", errors.Unwrap(failure)))

		return "", 0, failure
	}

	return identifier[:idx], seq, nil
}
