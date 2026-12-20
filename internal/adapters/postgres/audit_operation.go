// Package postgres opens YugabyteDB connection pools and stores and reads Tack's
// users, api_tokens, and org_members auth tables.
// Each repository change method writes audit change events to the operator outbox
// in the same transaction as the record change.
package postgres

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/audit"
)

// changeOperation reads the audit mutation operation from ctx and sets its verb
// and organization ID. It returns an error wrapping
// audit.ErrMissingMutationContext when ctx lacks a valid operation.
func changeOperation(ctx context.Context, verb audit.Verb, orgID uuid.UUID) (audit.Event, error) {
	operation, err := audit.RequireMutationContext(ctx)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.change.context_missing",
			slog.String("verb", string(verb)),
			slog.String("err", err.Error()),
		)

		return audit.Event{}, fmt.Errorf("record %s in org %s: %w", verb, orgID, err)
	}

	operation.Verb = string(verb)
	operation.Context.OrgID = orgID

	return operation, nil
}
