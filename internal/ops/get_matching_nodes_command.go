package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

type inspectFindInput struct {
	clispec.InputMarker

	OrgID    string
	NodeType string
	Limit    int
}

func inspectFindOp(factory *cli.Factory) clispec.Operation[inspectFindInput] {
	return clispec.Operation[inspectFindInput]{
		Name:     clispec.Name{Canonical: "find", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    inspectFindSpec(),
		Group:    inspectGroup,
		Aliases:  nil,
		Hidden:   false,
		Short:    "List node views by org and optional node type",
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[inspectFindInput]{
			clispec.StringParam(
				"org",
				"org UUID",
				"",
				true,
				func(in *inspectFindInput, v string) { in.OrgID = v },
			),
			clispec.StringParam(
				"type",
				"node type key",
				"",
				false,
				func(in *inspectFindInput, v string) { in.NodeType = v },
			),
			clispec.IntParam(
				"limit",
				"max rows",
				defaultInspectLimit,
				func(in *inspectFindInput, v int) { in.Limit = v },
			),
		},
		New: func() inspectFindInput {
			return inspectFindInput{
				InputMarker: clispec.InputMarker{},
				OrgID:       "",
				NodeType:    "",
				Limit:       defaultInspectLimit,
			}
		},
		Run: func(ctx context.Context, input inspectFindInput, sink clispec.ResultSink) error {
			if input.Limit <= 0 {
				return errInspectFindLimit
			}

			orgID, err := uuid.Parse(strings.TrimSpace(input.OrgID))
			if err != nil {
				slog.ErrorContext(ctx, "inspect.find_bad_org", slog.String("err", err.Error()))

				return fmt.Errorf("inspect find: --org must be a UUID: %w", err)
			}

			query := node.ListQuery{
				OrgID:            orgID,
				NodeType:         input.NodeType,
				ByProperty:       nil,
				BySourceRelation: nil,
				ByTargetRelation: nil,
				CreatedAfter:     nil,
				CreatedBefore:    nil,
				PropFilters:      nil,
				Limit:            input.Limit,
				Cursor:           "",
			}
			env, err := NewEnv(ctx, factory.Cfg)
			if err != nil {
				return err
			}
			defer env.Close()
			views, err := env.Stores.Views.List(ctx, query)
			if err != nil {
				slog.ErrorContext(ctx, "inspect.find_list_failed", slog.String("err", err.Error()))

				return fmt.Errorf("inspect find: list views: %w", err)
			}

			return writeCommandResult(
				ctx,
				sink,
				inspectListResult{
					ResultMarker: clispec.ResultMarker{},
					Command:      "inspect.find",
					Query:        query,
					Count:        len(views),
					Views:        views,
				},
			)
		},

		DryRun: nil,
	}
}
