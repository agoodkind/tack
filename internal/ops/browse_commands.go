package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

var errInspectQueryValue = errors.New("inspect query: --value must be valid JSON")

var errInspectQueryLimit = errors.New("inspect query: --limit must be greater than zero")

var errInspectFindLimit = errors.New("inspect find: --limit must be greater than zero")

const defaultInspectLimit = 50

// inspectReadResult is the JSON payload for a single-node inspect read.
type inspectReadResult struct {
	clispec.ResultMarker

	Command   string                           `json:"command"`
	NodeID    uuid.UUID                        `json:"node_id"`
	Selection *repairSelectedNode              `json:"selection"`
	Resolve   *node.Resolve                    `json:"resolve"`
	View      *node.View                       `json:"view"`
	Primary   *node.Node                       `json:"primary"`
	Records   *fdbadapter.NodeInspectionReport `json:"records,omitempty"`
}

// inspectListResult is the JSON payload shared by inspect find and
// inspect query.
type inspectListResult struct {
	clispec.ResultMarker

	Command string         `json:"command"`
	Query   node.ListQuery `json:"query"`
	Count   int            `json:"count"`
	Views   []*node.View   `json:"views"`
}

type inspectReadInput struct {
	clispec.InputMarker

	NodeID  string
	Records bool
}

func inspectReadOp(factory *cli.Factory) clispec.Operation[inspectReadInput] {
	return clispec.Operation[inspectReadInput]{
		Name:     clispec.Name{Canonical: "read", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    inspectReadSpec(),
		Group:    inspectGroup,
		Aliases:  nil,
		Hidden:   false,
		Short:    "Read one node, including resolve, view, and primary payloads",
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[inspectReadInput]{
			clispec.StringParam(
				"node",
				"node UUID",
				"",
				true,
				func(in *inspectReadInput, v string) { in.NodeID = v },
			),
			clispec.BoolParam(
				"records",
				"include raw inspection rows",
				false,
				func(in *inspectReadInput, v bool) { in.Records = v },
			),
		},
		New: func() inspectReadInput {
			return inspectReadInput{InputMarker: clispec.InputMarker{}, NodeID: "", Records: false}
		},
		Run: func(ctx context.Context, input inspectReadInput, sink clispec.ResultSink) error {
			nodeID, err := uuid.Parse(strings.TrimSpace(input.NodeID))
			if err != nil {
				slog.ErrorContext(ctx, "inspect.read_bad_node", slog.String("err", err.Error()))

				return fmt.Errorf("inspect read: --node must be a UUID: %w", err)
			}

			env, err := NewEnv(ctx, factory.Cfg)
			if err != nil {
				return err
			}
			defer env.Close()
			report, err := env.Stores.Inspect.QueryNodeRecords(ctx, nodeID)
			if err != nil {
				slog.ErrorContext(ctx, "inspect.read_query_failed", slog.String("err", err.Error()))

				return fmt.Errorf("inspect read: inspect node %s: %w", nodeID, err)
			}

			selection := selectRepairNode(report)
			result := inspectReadResult{
				ResultMarker: clispec.ResultMarker{},
				Command:      "inspect.read",
				NodeID:       nodeID,
				Selection:    selection,
				Resolve:      report.Resolve,
				View:         selection.NodeView,
				Primary:      selection.Node,
				Records:      nil,
			}
			if input.Records {
				result.Records = report
			}

			return writeCommandResult(ctx, sink, result)
		},

		DryRun: nil,
	}
}
