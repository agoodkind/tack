package testenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	opensearch "github.com/opensearch-project/opensearch-go/v5"
	"github.com/opensearch-project/opensearch-go/v5/opensearchapi"
)

const openSearchCreateIndexBlock = "cluster.blocks.create_index"

var errOpenSearchCreateIndexBlocked = errors.New("OpenSearch fixture blocks index creation")

type openSearchFilesystemCounters struct {
	Nodes map[string]struct {
		FS struct {
			Total map[string]*int64 `json:"total"`
		} `json:"fs"`
	} `json:"nodes"`
}

// CheckOpenSearchDiskReadiness records only block settings, watermarks and
// filesystem counters. A blocked fixture also reports disk-monitor
// messages.
//
// Tests can distinguish a disk block from a failed readiness request.
//
//	Expected error: OpenSearch fixture blocks index creation
func CheckOpenSearchDiskReadiness(ctx context.Context, fixture OpenSearchFixture) error {
	ctx, cancel := context.WithTimeout(ctx, openSearchProbeTimeout)
	defer cancel()
	client, err := newOpenSearchProbeClient(fixture)
	if err != nil {
		return diskReadinessFailure(ctx, fmt.Errorf("create the disk readiness client: %w", err))
	}

	defer func() { _ = client.Close() }()

	return openSearchDiskReadiness(ctx, client, fixture)
}

func openSearchDiskReadiness(
	ctx context.Context,
	client *opensearch.Client,
	fixture OpenSearchFixture,
) error {
	settings, err := opensearch.Execute[opensearchapi.ClusterGetSettingsResp](
		ctx,
		client,
		http.MethodGet,
		&opensearchapi.ClusterGetSettingsReq{
			Params: &opensearchapi.ClusterGetSettingsParams{
				FlatSettings:    new(true),
				IncludeDefaults: new(true),
				FilterPath: []string{
					"*.cluster*create_index*",
					"*.cluster*watermark*",
				},
			},
		},
		nil,
	)
	if err != nil {
		return diskReadinessFailure(
			ctx,
			fmt.Errorf("read the create-index readiness settings: %w", err),
		)
	}

	if settings == nil {
		return diskReadinessFailure(ctx, errTheCreateIndexReadinessSettingsRequestDidNot)
	}

	if settings.IsError() {
		return diskReadinessFailure(
			ctx,
			fmt.Errorf("%w %d", errReadTheCreateIndexReadinessSettingsHTTP, settings.StatusCode),
		)
	}

	var effective opensearchapi.ClusterGetSettingsResp
	if err := json.Unmarshal(settings.RawBody(), &effective); err != nil {
		return diskReadinessFailure(
			ctx,
			fmt.Errorf("decode the create-index readiness settings: %w", err),
		)
	}

	blocked := effective.Defaults[openSearchCreateIndexBlock]
	if value, found := effective.Persistent[openSearchCreateIndexBlock]; found {
		blocked = value
	}

	if value, found := effective.Transient[openSearchCreateIndexBlock]; found {
		blocked = value
	}

	if len(blocked) == 0 {
		return diskReadinessFailure(ctx, errTheReadinessResponseOmittedClusterBlocksCreate)
	}

	return checkFilesystem(ctx, client, fixture, blocked, settings.RawBody())
}
