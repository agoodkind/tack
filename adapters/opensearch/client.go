package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	opensearch "github.com/opensearch-project/opensearch-go/v5"
	"github.com/opensearch-project/opensearch-go/v5/opensearchapi"
	"goodkind.io/tack/core/telemetry"
)

// Adapter owns three official OpenSearch clients. The main client sends
// every request except the query predict and point in time creation. A
// second client sends the query predict. A third client creates points in
// time.
type Adapter struct {
	client *opensearch.Client
	api    *opensearchapi.Client
	// predictClient sends the query predict request once without a per-attempt
	// timeout. It does not retry after a timeout. A retry after a timeout repeats
	// model work that OpenSearch is still computing.
	predictClient *opensearch.Client
	// snapshotAPI sends each point in time create request once with RequestTimeout.
	// It does not retry after a timeout or an HTTP error response.
	snapshotAPI *opensearchapi.Client
	observer    *endpointObserver
}

// New constructs the official client after validating native settings.
//
// The client uses the configured search endpoint.
//
//	Config{Endpoint: "https://search:9200"}
func New(ctx context.Context, cfg Config) (*Adapter, error) {
	if err := cfg.Validate(ctx); err != nil {
		wrapped := fmt.Errorf("create OpenSearch client: %w", err)
		if !isLoggedModelError(err) {
			telemetry.L(ctx).ErrorContext(
				ctx,
				"search.client.create_failed",
				slog.String("err", wrapped.Error()),
			)
		}

		return nil, wrapped
	}

	observer := newEndpointObserver()
	api, err := opensearchapi.NewClient(opensearchapi.Config{Client: cfg.ClientConfig(observer)})
	if err != nil {
		wrapped := fmt.Errorf("create OpenSearch client: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.client.create_failed",
			slog.String("err", wrapped.Error()),
		)

		return nil, wrapped
	}

	predictClient, err := opensearch.NewClient(cfg.predictClientConfig(observer))
	if err != nil {
		wrapped := fmt.Errorf(
			"create OpenSearch predict client: %w",
			errors.Join(err, api.Client.Close()),
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.client.create_failed",
			slog.String("err", wrapped.Error()),
		)

		return nil, wrapped
	}

	snapshotAPI, err := opensearchapi.NewClient(opensearchapi.Config{
		Client: cfg.snapshotClientConfig(observer),
	})
	if err != nil {
		wrapped := fmt.Errorf(
			"create OpenSearch snapshot client: %w",
			errors.Join(err, api.Client.Close(), predictClient.Close()),
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.client.create_failed",
			slog.String("err", wrapped.Error()),
		)

		return nil, wrapped
	}

	return &Adapter{
		client:        api.Client,
		api:           api,
		predictClient: predictClient,
		snapshotAPI:   snapshotAPI,
		observer:      observer,
	}, nil
}

// Close stops the transport resources of all three official clients.
//
// A successful shutdown returns nil.
//
//	nil
func (a *Adapter) Close(ctx context.Context) error {
	if err := errors.Join(
		a.client.Close(),
		a.predictClient.Close(),
		a.snapshotAPI.Client.Close(),
	); err != nil {
		wrapped := fmt.Errorf("close OpenSearch client: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.client.close_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	return nil
}

// CreateIndex creates one strict native semantic index.
//
// The index name identifies the new physical index.
//
//	"pages-v1"
func (a *Adapter) CreateIndex(ctx context.Context, index string, spec IndexSpec) error {
	if err := spec.Validate(ctx); err != nil {
		wrapped := fmt.Errorf("validate OpenSearch index %q: %w", index, err)
		if !isLoggedModelError(err) {
			telemetry.L(ctx).ErrorContext(
				ctx,
				"search.index.invalid",
				slog.String("err", wrapped.Error()),
				slog.String("index", index),
			)
		}

		return wrapped
	}

	mapping, err := spec.Mapping(ctx)
	if err != nil {
		wrapped := fmt.Errorf("build OpenSearch mapping for %q: %w", index, err)
		if !isLoggedModelError(err) {
			telemetry.L(ctx).ErrorContext(
				ctx,
				"search.index.encode_failed",
				slog.String("err", wrapped.Error()),
				slog.String("index", index),
			)
		}

		return wrapped
	}

	body, err := json.Marshal(indexBody{
		Settings: indexSettings{
			NumberOfShards:        spec.Primaries,
			NumberOfRoutingShards: spec.RoutingShards,
			NumberOfReplicas:      spec.Replicas,
		},
		Mappings: mapping,
	})
	if err != nil {
		wrapped := fmt.Errorf("encode OpenSearch mapping: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.index.encode_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	response, err := a.api.Indices.Create(
		ctx,
		opensearchapi.IndicesCreateReq{Index: index, BodyReader: bytes.NewReader(body)},
	)
	if err != nil {
		wrapped := fmt.Errorf("create OpenSearch index %q: %w", index, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.index.create_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	if response.Inspect().Response != nil && response.Inspect().Response.IsError() {
		wrapped := &searchError{
			message: fmt.Sprintf(
				"create OpenSearch index %q: %s",
				index,
				response.Inspect().Response.String(),
			),
		}
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.index.create_rejected",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	return nil
}

// SetReplicas changes the replica count without changing mappings.
//
// The new count applies to the specified physical index.
//
//	2
func (a *Adapter) SetReplicas(ctx context.Context, index string, replicas int) error {
	if replicas < 0 {
		wrapped := errOpenSearchReplicasMustBeNonnegative
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.replicas.invalid",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	body, err := json.Marshal(indexSettingsBody{
		Index: indexSettings{
			NumberOfShards:        0,
			NumberOfRoutingShards: 0,
			NumberOfReplicas:      replicas,
		},
	})
	if err != nil {
		wrapped := fmt.Errorf("encode OpenSearch settings: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.replicas.encode_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	response, err := a.api.Indices.PutSettings(
		ctx,
		&opensearchapi.IndicesPutSettingsReq{
			Indices:    []string{index},
			BodyReader: bytes.NewReader(body),
		},
	)
	if err != nil {
		wrapped := fmt.Errorf("set OpenSearch replicas for %q: %w", index, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.replicas.update_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	if response.Inspect().Response != nil && response.Inspect().Response.IsError() {
		wrapped := &searchError{
			message: fmt.Sprintf(
				"set OpenSearch replicas for %q: %s",
				index,
				response.Inspect().Response.String(),
			),
		}
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.replicas.update_rejected",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	return nil
}

// IndexInfo reads mapping metadata used by the verification command.
//
// The result identifies the mapping for the requested index.
//
//	IndexInfo{}
func (a *Adapter) IndexInfo(ctx context.Context, index string) (IndexInfo, error) {
	response, err := a.api.Indices.GetMapping(
		ctx,
		&opensearchapi.IndicesGetMappingReq{Indices: []string{index}},
	)
	if err != nil {
		wrapped := fmt.Errorf(
			"read OpenSearch mapping %q: %w",
			index,
			engineCause(ctx, response.Inspect().Response, err),
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.mapping.read_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return IndexInfo{}, wrapped
	}

	var indices map[string]struct {
		Mappings json.RawMessage `json:"mappings"`
	}
	if err := json.NewDecoder(response.RawBody()).Decode(&indices); err != nil {
		return IndexInfo{}, engineFailure(
			ctx,
			"search.mapping.decode_failed",
			"decode mapping "+index,
			index,
			err,
		)
	}

	entry, ok := indices[index]
	if !ok {
		wrapped := &searchError{message: fmt.Sprintf("OpenSearch mapping %q is absent", index)}
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.mapping.absent",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return IndexInfo{}, wrapped
	}

	var mapping struct {
		Meta mappingMeta `json:"_meta"`
	}
	if err := json.Unmarshal(entry.Mappings, &mapping); err != nil {
		wrapped := fmt.Errorf("decode OpenSearch mapping %q: %w", index, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.mapping.decode_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return IndexInfo{}, wrapped
	}

	return IndexInfo{
		MappingVersion:  mapping.Meta.MappingVersion,
		ModelID:         mapping.Meta.ModelID,
		TokenizerSHA256: mapping.Meta.TokenizerSHA256,
	}, nil
}

// Ping verifies the configured endpoint through the official client.
//
// A successful check returns nil.
//
//	nil
func (a *Adapter) Ping(ctx context.Context) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	if err != nil {
		wrapped := fmt.Errorf("create OpenSearch ping request: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.ping.request_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	response, err := a.client.Stream(request)
	if err != nil {
		wrapped := fmt.Errorf("ping OpenSearch: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.ping.failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	if response.StatusCode >= http.StatusBadRequest {
		_ = response.Body.Close()
		wrapped := &searchError{message: "ping OpenSearch: status " + response.Status}
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.ping.rejected",
			slog.String("err", wrapped.Error()),
			slog.Int("status_code", response.StatusCode),
		)

		return wrapped
	}

	_ = response.Body.Close()

	return nil
}
