// Package runtime assembles the server object graph, including its datastores,
// audit runtime, node service, MCP handler, and auth middleware.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	mcpadapter "goodkind.io/tack/internal/adapters/mcp"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/auth"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/domain/org"
	"goodkind.io/tack/internal/service"
)

// Graph is the assembled runtime object graph. Callers own it for the process
// lifetime and must call Close when done.
type Graph struct {
	MCPHandler     *mcpadapter.Handler
	AuthMiddleware func(http.Handler) http.Handler
	// ProductReads begins, renews, and finalizes product read admissions and recovers expired admissions.
	ProductReads audit.ReadLifecycle
	// Requests saves audit events for public HTTP reads in ProductReads.
	Requests *mcpadapter.RequestRecorder
	// MCPRoute serves the MCP endpoint with Requests, AuthMiddleware, and MCPHandler.
	MCPRoute http.Handler
	// Routes serves MCPRoute, health checks, diagnostics, and unregistered paths with request recording.
	Routes        *http.ServeMux
	accounts      accountRuntime
	fdbStores     *fdbadapter.Stores
	audit         auditRuntime
	search        searchRuntime
	searchCancel  context.CancelFunc
	searchWorkers sync.WaitGroup
	searchStarted bool
	nodes         *service.NodeService
	deletes       deleteResumer
	modelRepair   modelRepairLoop
	auditReads    *auditReadRecovery
}

// BuildGraph opens the configured datastores and assembles the node service,
// MCP handler, and auth middleware. The auth middleware and the MCP handler
// record events with the audit recorder of this graph. On failure it releases
// anything it already opened and returns the error.
func BuildGraph(ctx context.Context, cfg *config.Config) (*Graph, error) {
	accounts, err := buildAccounts(ctx, cfg)
	if err != nil {
		slog.ErrorContext(ctx, "server.sql_failed", slog.String("err", err.Error()))
		return nil, fmt.Errorf("runtime: open accounts: %w", err)
	}

	fdbStores, err := fdbadapter.NewStores(cfg.FDBClusterFile, cfg.FDBTransactionTimeout, accounts.postgresPool)
	if err != nil {
		slog.ErrorContext(ctx, "server.foundationdb_failed", slog.String("err", err.Error()))
		accounts.close()

		return nil, fmt.Errorf("runtime: foundationdb: %w", err)
	}

	// The graph owns the one production clock. Source writes stamp search
	// work with it, and the search workers read leases and slice budgets
	// from it.
	source := clock.Wall{}
	fdbStores.UseClock(source)
	// When OPENSEARCH_ENDPOINT is set, source writes schedule search work and
	// the MCP handler reads the metadata epoch.
	var epochs mcpadapter.MetadataEpochReader
	if cfg.SearchEndpoint != "" {
		fdbStores.EnableSearchWork()
		epochs = fdbStores.Views
	}

	orgMembers := auth.NewCachedMembers(
		accounts.members,
		cfg.AuthMembershipCacheLifetime,
		cfg.AuthMembershipCacheSize,
	)
	nodeSvc, err := buildNodeService(ctx, fdbStores, orgMembers)
	if err != nil {
		accounts.close()
		return nil, err
	}

	auditRuntimeDeps, err := buildAuditRuntime(ctx, cfg, fdbStores.OpsOutbox)
	if err != nil {
		accounts.close()
		return nil, err
	}

	search, err := buildSearchRuntime(ctx, cfg, fdbStores, source)
	if err != nil {
		slog.ErrorContext(ctx, "server.search_failed", slog.String("err", err.Error()))
		auditRuntimeDeps.Close()
		accounts.close()

		return nil, err
	}

	searchBinding, err := buildSearchQuery(ctx, cfg, fdbStores, search, source)
	if err != nil {
		if search.adapter != nil {
			err = errors.Join(err, search.adapter.Close(ctx))
		}

		slog.ErrorContext(ctx, "server.search_failed", slog.String("err", err.Error()))
		auditRuntimeDeps.Close()
		accounts.close()

		return nil, err
	}

	tokenRepo := auth.NewCachedTokenValidator(
		accounts.tokens,
		cfg.AuthTokenCacheLifetime,
		cfg.AuthTokenCacheSize,
	)
	userRepo := auth.NewCachedUsers(
		accounts.users,
		cfg.AuthUserCacheLifetime,
		cfg.AuthUserCacheSize,
	)
	// A cold request reads the token and its holder's org set in one query,
	// so it costs one ledger read, not two (criterion 12).
	tokenRepo.PrimeMembers(orgMembers)

	mcpHandler := mcpadapter.NewHandler(mcpadapter.Deps{
		NodeSvc:            nodeSvc,
		Nodes:              fdbStores.Nodes,
		Reader:             fdbStores.Views,
		NodeTypes:          fdbStores.NodeTypes,
		PropertyDefs:       fdbStores.PropertyDefs,
		Relationships:      fdbStores.Relationships,
		RelationshipLister: fdbStores.Relationships,
		Members:            orgMembers,
		Users:              userRepo,
		Search:             searchBinding,
		Epochs:             epochs,
		AuditRecorder:      auditRuntimeDeps.Recorder,
	})
	authMiddleware := buildAuthMiddleware(cfg, tokenRepo, orgMembers, auditRuntimeDeps.Recorder)
	productReads := fdbStores.AuditReads(source)
	var requestOutbox audit.BatchOutboxWriter = audit.NewBatchAppendOutbox(fdbStores.OpsOutbox)
	if cfg.SQLBackend == config.SQLBackendTiDB {
		requestOutbox = audit.NewAdmissionOutbox(requestOutbox)
	}

	requests := mcpadapter.NewRequestRecorder(requestOutbox)

	graph := &Graph{
		MCPHandler:     mcpHandler,
		AuthMiddleware: authMiddleware,
		ProductReads:   productReads,
		Requests:       requests,
		MCPRoute:       requests.MCP(authMiddleware, mcpHandler),
		Routes:         nil,
		accounts:       accounts,
		fdbStores:      fdbStores,
		audit:          auditRuntimeDeps,
		search:         search,
		searchCancel:   nil,
		searchWorkers:  sync.WaitGroup{},
		searchStarted:  false,
		nodes:          nodeSvc,
		deletes:        deleteResumer{cancel: nil, loop: sync.WaitGroup{}, started: false},
		modelRepair:    modelRepairLoop{cancel: nil, loop: sync.WaitGroup{}, started: false},
		auditReads:     accounts.readRecovery(productReads),
	}
	graph.Routes = NewRoutes(requests, graph.MCPRoute, graph.healthHandler())

	return graph, nil
}

func buildNodeService(
	ctx context.Context,
	stores *fdbadapter.Stores,
	members org.MemberRepository,
) (*service.NodeService, error) {
	nodeSvc, err := service.NewNodeService(
		stores.Nodes,
		stores.Views,
		stores.NodeTypes,
		stores.PropertyDefs,
		stores.Relationships,
		stores.NodeDeleter,
		members,
		stores.Relationships,
	)
	if err != nil {
		slog.ErrorContext(ctx, "server.node_service_failed", slog.String("err", err.Error()))
		return nil, fmt.Errorf("runtime: node service: %w", err)
	}

	return nodeSvc, nil
}
