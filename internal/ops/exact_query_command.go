package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

type inspectQueryInput struct {
	clispec.InputMarker

	OrgID    string
	NodeType string
	Property string
	Value    string
	Limit    int
}

func inspectQueryOp(factory *cli.Factory) clispec.Operation[inspectQueryInput] {
	return clispec.Operation[inspectQueryInput]{
		Name:     clispec.Name{Canonical: "query", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    inspectQuerySpec(),
		Group:    inspectGroup,
		Aliases:  nil,
		Hidden:   false,
		Short:    "Filter node views by indexed property equality",
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[inspectQueryInput]{
			clispec.StringParam(
				"org",
				"org UUID",
				"",
				true,
				func(in *inspectQueryInput, v string) { in.OrgID = v },
			),
			clispec.StringParam(
				"type",
				"node type key",
				"",
				false,
				func(in *inspectQueryInput, v string) { in.NodeType = v },
			),
			clispec.StringParam(
				"property",
				"property name",
				"",
				true,
				func(in *inspectQueryInput, v string) { in.Property = v },
			),
			clispec.StringParam(
				"value",
				"property value as JSON",
				"",
				true,
				func(in *inspectQueryInput, v string) { in.Value = v },
			),
			clispec.IntParam(
				"limit",
				"max rows",
				defaultInspectLimit,
				func(in *inspectQueryInput, v int) { in.Limit = v },
			),
		},
		New: func() inspectQueryInput {
			return inspectQueryInput{
				InputMarker: clispec.InputMarker{},
				OrgID:       "",
				NodeType:    "",
				Property:    "",
				Value:       "",
				Limit:       defaultInspectLimit,
			}
		},
		Run: func(ctx context.Context, input inspectQueryInput, sink clispec.ResultSink) error {
			return runInspectQuery(ctx, factory, input, sink)
		},

		DryRun: nil,
	}
}

func runInspectQuery(
	ctx context.Context,
	factory *cli.Factory,
	input inspectQueryInput,
	sink clispec.ResultSink,
) error {
	if input.Limit <= 0 {
		return errInspectQueryLimit
	}

	rawValue := json.RawMessage(input.Value)
	if !json.Valid(rawValue) {
		return errInspectQueryValue
	}

	orgID, err := uuid.Parse(strings.TrimSpace(input.OrgID))
	if err != nil {
		slog.ErrorContext(ctx, "inspect.query_bad_org", slog.String("err", err.Error()))

		return fmt.Errorf("inspect query: --org must be a UUID: %w", err)
	}

	query := node.ListQuery{
		OrgID:            orgID,
		NodeType:         input.NodeType,
		ByProperty:       nil,
		BySourceRelation: nil,
		ByTargetRelation: nil,
		CreatedAfter:     nil,
		CreatedBefore:    nil,
		PropFilters:      []node.PropertyMatch{{PropName: input.Property, Value: rawValue}},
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
		slog.ErrorContext(ctx, "inspect.query_list_failed", slog.String("err", err.Error()))

		return fmt.Errorf("inspect query: list views: %w", err)
	}

	return writeCommandResult(
		ctx,
		sink,
		inspectListResult{
			ResultMarker: clispec.ResultMarker{},
			Command:      "inspect.query",
			Query:        query,
			Count:        len(views),
			Views:        views,
		},
	)
}
