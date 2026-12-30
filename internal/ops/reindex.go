package ops

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/internal/clispec"
)

func init() {
	Register(Operation{
		Name:        "reindex",
		Lifetime:    clispec.Permanent,
		Audit:       audit.Spec{Verb: string(audit.VerbOpsReindex), Mutates: true},
		Description: "Backfill secondary property index entries for every existing node. Idempotent; safe to re-run.",
		Run:         runReindex,
	})
}

func runReindex(ctx context.Context, env *Env) error {
	orgIDs, err := listOrgIDs(ctx, env)
	if err != nil {
		return err
	}

	for orgID := range orgIDs {
		types, err := env.Stores.NodeTypes.List(ctx, orgID)
		if err != nil {
			env.Log.ErrorContext(
				ctx,
				"reindex: list node types",
				slog.String("org_id", orgID.String()),
				slog.String("err", err.Error()),
			)
			continue
		}

		defs, err := env.Stores.PropertyDefs.List(ctx, orgID)
		if err != nil {
			env.Log.ErrorContext(
				ctx,
				"reindex: list property defs",
				slog.String("org_id", orgID.String()),
				slog.String("err", err.Error()),
			)
			continue
		}

		for _, nt := range types {
			indexed := indexedPropsFor(nt, defs)
			if len(indexed) == 0 {
				continue
			}

			views, err := env.Stores.Views.List(
				ctx,
				node.ListQuery{
					OrgID:    orgID,
					NodeType: nt.TypeKey,

					ByProperty:       nil,
					BySourceRelation: nil,
					ByTargetRelation: nil,
					CreatedAfter:     nil,
					CreatedBefore:    nil,
					PropFilters:      nil,
					Limit:            0,
					Cursor:           "",
				},
			)
			if err != nil {
				env.Log.ErrorContext(
					ctx,
					"reindex: list views",
					slog.String("org_id", orgID.String()),
					slog.String("type", nt.TypeKey),
					slog.String("err", err.Error()),
				)
				continue
			}

			for _, v := range views {
				n, err := env.Stores.Nodes.Get(ctx, orgID, v.ID)
				if err != nil || n == nil {
					continue
				}

				if err := env.Stores.Nodes.EnsurePropertyIndex(ctx, n, indexed); err != nil {
					env.Log.WarnContext(
						ctx,
						"reindex: write index",
						slog.String("node_id", n.ID.String()),
						slog.String("type", nt.TypeKey),
						slog.String("err", err.Error()),
					)
					continue
				}
			}

			env.Log.DebugContext(
				ctx,
				"reindex.type",
				slog.String("org_id", orgID.String()),
				slog.String("type", nt.TypeKey),
				slog.Int("nodes", len(views)),
				slog.Any("props", indexed),
			)
		}
	}

	return nil
}

// listOrgIDs reads distinct org_id values from SQL org_members.
// FDB entity stores require orgID and do not provide an all-org scan.
func listOrgIDs(ctx context.Context, env *Env) (map[uuid.UUID]struct{}, error) {
	return listTiDBOrgIDs(ctx, env)
}

// indexedPropsFor selects indexed PropertyDefs that apply to nt using the
// service layer's create-time predicate. Backfills and new nodes require
// the same indexes.
func indexedPropsFor(nt *node.Type, defs []*node.PropertyDef) []string {
	out := make([]string, 0, len(defs))
	for _, d := range defs {
		if !d.Indexed {
			continue
		}

		if len(d.AppliesToFeatures) == 0 || nt.Features.HasAny(d.AppliesToFeatures...) {
			out = append(out, d.Name)
		}
	}

	return out
}
