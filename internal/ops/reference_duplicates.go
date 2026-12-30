package ops

import (
	"context"
	"fmt"
	"log/slog"
	"sort"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/clispec"
)

func referenceDuplicatesOperation(name string) Operation {
	return Operation{
		Name:        name,
		Lifetime:    clispec.Permanent,
		Audit:       singletonReadSpec(audit.VerbOpsReferenceDuplicates, "reference/duplicates"),
		Description: "Report nodes that render the same reference for an org-declared template without changing state.",
		Run:         runReferenceDuplicates,

		DryRun: nil,
	}
}

// DuplicateReference identifies a rendered reference shared by multiple nodes.
type DuplicateReference struct {
	// OrgID identifies the organization containing every node in the group.
	OrgID uuid.UUID
	// TemplateName identifies the template that rendered Encoded.
	TemplateName string
	// Encoded is the rendered human-readable reference.
	Encoded string
	// NodeIDs lists the duplicate candidates in stable order.
	NodeIDs []uuid.UUID
}

func runReferenceDuplicates(ctx context.Context, env *Env) error {
	duplicates, err := FindDuplicateReferences(ctx, env)
	if err != nil {
		return err
	}

	for _, duplicate := range duplicates {
		env.Log.WarnContext(
			ctx,
			"reference.duplicate",
			slog.String("org_id", duplicate.OrgID.String()),
			slog.String("template", duplicate.TemplateName),
			slog.String("reference", duplicate.Encoded),
			slog.Any("node_ids", duplicate.NodeIDs),
		)
	}

	env.Log.InfoContext(ctx, "reference.duplicates.completed", slog.Int("groups", len(duplicates)))

	return nil
}

// FindDuplicateReferences returns duplicate rendered references.
//
// The function reads organization IDs from org_members and groups
// references by organization, template name, and rendered value across node
// types. Each group contains at least two node IDs. The function logs and
// skips references that fail to render. It sorts groups by organization ID,
// template name, and value, and sorts each group's node IDs.
//
//	[]DuplicateReference{}
func FindDuplicateReferences(ctx context.Context, env *Env) ([]DuplicateReference, error) {
	orgIDs, err := listOrgIDs(ctx, env)
	if err != nil {
		return nil, err
	}

	duplicates := make([]DuplicateReference, 0)

	for orgID := range orgIDs {
		orgDuplicates, findErr := findOrgDuplicateReferences(ctx, env, orgID)
		if findErr != nil {
			wrapped := fmt.Errorf("find duplicate references for org %s: %w", orgID, findErr)
			env.Log.WarnContext(
				ctx,
				"reference.duplicates.org_failed",
				slog.String("org_id", orgID.String()),
				slog.String("err", wrapped.Error()),
			)

			return nil, wrapped
		}

		duplicates = append(duplicates, orgDuplicates...)
	}

	sort.Slice(
		duplicates,
		func(left, right int) bool {
			if duplicates[left].OrgID != duplicates[right].OrgID {
				return duplicates[left].OrgID.String() < duplicates[right].OrgID.String()
			}

			if duplicates[left].TemplateName != duplicates[right].TemplateName {
				return duplicates[left].TemplateName < duplicates[right].TemplateName
			}

			return duplicates[left].Encoded < duplicates[right].Encoded
		},
	)

	return duplicates, nil
}
