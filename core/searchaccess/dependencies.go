package searchaccess

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// Dependents reads one bounded page of the resources that derive their
// access from resourceID.
//
// It reads each version of versions in order. The cursor records the version
// position and that compiler's cursor.
//
//	Limit: 25
func (s *PolicySet) Dependents(
	ctx context.Context,
	versions []string,
	orgID uuid.UUID,
	resourceID uuid.UUID,
	cursor string,
	limit int,
) (node.IDPage, error) {
	position, inner, err := parseDependentCursor(cursor)
	if err != nil {
		wrapped := fmt.Errorf("parse dependent cursor of resource %s: %w", resourceID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.dependent_cursor_invalid",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", resourceID.String()),
		)

		return node.IDPage{}, loggedAccessError{err: wrapped}
	}

	if position >= len(versions) {
		return node.IDPage{IDs: []uuid.UUID{}, NextCursor: "", Done: true}, nil
	}

	compiler, err := s.compiler(ctx, versions[position], resourceID)
	if err != nil {
		return node.IDPage{}, err
	}

	page, err := compiler.Dependents(ctx, orgID, resourceID, inner, limit)
	if err != nil {
		return node.IDPage{}, WithContext(
			"list search access dependents under "+versions[position],
			err,
		)
	}

	switch {
	case !page.Done:
		page.NextCursor = formatDependentCursor(position, page.NextCursor)
	case position+1 < len(versions):
		page.NextCursor = formatDependentCursor(position+1, "")
		page.Done = false
	default:
		page.NextCursor = ""
	}

	return page, nil
}

func formatDependentCursor(position int, inner string) string {
	return strconv.Itoa(position) + ":" + inner
}

func parseDependentCursor(cursor string) (int, string, error) {
	if cursor == "" {
		return 0, "", nil
	}

	positionText, inner, found := strings.Cut(cursor, ":")
	if !found {
		return 0, "", errDependentCursorHasNoVersionPosition
	}

	position, err := strconv.Atoi(positionText)
	if err != nil || position < 0 {
		return 0, "", validationError(
			fmt.Sprintf("dependent cursor version position %q is invalid", positionText),
		)
	}

	return position, inner, nil
}

func (s *PolicySet) compiler(
	ctx context.Context,
	version string,
	resourceID uuid.UUID,
) (*OrgScopeCompiler, error) {
	compiler := s.compilers[version]
	if compiler == nil {
		wrapped := validationError(
			fmt.Sprintf(
				"compile search access version %q for resource %s: unsupported policy",
				version,
				resourceID,
			),
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.policy_unsupported",
			slog.String("err", wrapped.Error()),
			slog.String("version", version),
		)

		return nil, loggedAccessError{err: wrapped}
	}

	return compiler, nil
}

type loggedAccessError struct{ err error }

func (e loggedAccessError) Error() string { return e.err.Error() }
func (e loggedAccessError) Unwrap() error { return e.err }

type accessContextError struct {
	operation string
	err       error
}

func (e accessContextError) Error() string { return e.operation + ": " + e.err.Error() }
func (e accessContextError) Unwrap() error { return e.err }

// WithContext prefixes err with operation and logs no event.
//
// The original message follows the operation label.
//
//	read node: unavailable
func WithContext(operation string, err error) error {
	return accessContextError{operation: operation, err: err}
}
