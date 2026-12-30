package testenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	opensearch "github.com/opensearch-project/opensearch-go/v5"
	"github.com/opensearch-project/opensearch-go/v5/opensearchapi"
	"goodkind.io/tack/core/telemetry"
)

func checkFilesystem(
	ctx context.Context,
	client *opensearch.Client,
	fixture OpenSearchFixture,
	blocked json.RawMessage,
	settingsBody []byte,
) error {
	var blockCause error
	if string(blocked) == `"true"` || string(blocked) == trueValue {
		blockCause = errOpenSearchCreateIndexBlocked
	}

	failFilesystem := func(cause error) error {
		return diskReadinessFailure(
			ctx,
			fmt.Errorf(
				"effective %s=%s; settings=%s; filesystem measurement failed: %w",
				openSearchCreateIndexBlock,
				blocked,
				settingsBody,
				errors.Join(blockCause, cause),
			),
		)
	}
	var filesystem json.RawMessage
	response, err := opensearch.Execute(
		ctx,
		client,
		http.MethodGet,
		&opensearchapi.NodesStatsReq{
			Metric: []string{"fs"},
			Params: &opensearchapi.NodesStatsParams{
				FilterPath: []string{"nodes.*.fs.total"},
			},
		},
		&filesystem,
	)
	if err != nil {
		return failFilesystem(
			fmt.Errorf("read the create-index readiness filesystem counters: %w", err),
		)
	}

	if response == nil {
		return failFilesystem(errTheCreateIndexReadinessFilesystemRequestDid)
	}

	if response.IsError() {
		return failFilesystem(
			fmt.Errorf(
				"%w %d",
				errReadTheCreateIndexReadinessFilesystemCounters,
				response.StatusCode,
			),
		)
	}

	if err := validateFilesystem(filesystem); err != nil {
		return failFilesystem(err)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.fixture_disk_readiness",
		slog.String("create_index_block", string(blocked)),
		slog.String("settings", string(settingsBody)),
		slog.String("filesystem", string(filesystem)),
	)
	if string(blocked) != `"true"` && string(blocked) != trueValue {
		return nil
	}

	logs := filteredOpenSearchDiskLogs(ctx, fixture)

	return diskReadinessFailure(
		ctx,
		fmt.Errorf(
			"%w: effective %s=%s; settings=%s; filesystem=%s; disk monitor log:\n%s",
			errOpenSearchCreateIndexBlocked,
			openSearchCreateIndexBlock,
			blocked,
			settingsBody,
			filesystem,
			logs,
		),
	)
}

func validateFilesystem(filesystem json.RawMessage) error {
	var counters openSearchFilesystemCounters
	if err := json.Unmarshal(filesystem, &counters); err != nil {
		slog.Error("search.filesystem_decode_failed", slog.Any("err", err))

		return fmt.Errorf("decode filesystem counters: %w", err)
	}

	if len(counters.Nodes) == 0 {
		return errTheFilesystemResponseDidNotIncludeAnyNodes
	}

	for nodeID, node := range counters.Nodes {
		for _, member := range []string{"total_in_bytes", "free_in_bytes", "available_in_bytes"} {
			if node.FS.Total[member] == nil {
				return fmt.Errorf(
					"%w %s did not report filesystem counter %s",
					errNode,
					nodeID,
					member,
				)
			}
		}
	}

	return nil
}

func filteredOpenSearchDiskLogs(ctx context.Context, fixture OpenSearchFixture) string {
	cli, err := dockerClient(ctx)
	if err != nil {
		return "disk monitor log unavailable: " + err.Error()
	}

	defer func() { _ = cli.Close() }()
	logs, err := engineLogTail(ctx, cli, fixture.Container)
	if err != nil {
		return "disk monitor log unavailable: " + err.Error()
	}

	var selected []string

	for line := range strings.SplitSeq(logs, "\n") {
		if strings.Contains(line, "DiskThresholdMonitor") {
			selected = append(selected, line)
		}
	}

	if len(selected) == 0 {
		return "the last " + engineLogLines + " engine log lines do not include DiskThresholdMonitor messages"
	}

	return strings.Join(selected, "\n")
}

func diskReadinessFailure(ctx context.Context, err error) error {
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.fixture_disk_readiness_failed",
		slog.String("err", err.Error()),
	)

	return err
}
