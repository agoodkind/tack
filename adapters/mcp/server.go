package mcp

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"goodkind.io/tack/adapters/mcp/tools"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/auth"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/domain/org"
	"goodkind.io/tack/core/domain/user"
	"goodkind.io/tack/core/service"
	"goodkind.io/tack/core/telemetry"
)

const serverCacheTTL = 60 * time.Second

// MetadataEpochReader returns the metadata epoch values for the specified
// organizations as one string. Two reads for the same organizations return
// equal strings only when no organization's epoch changed between them.
type MetadataEpochReader interface {
	MetadataEpoch(ctx context.Context, orgIDs []uuid.UUID) (string, error)
}

type cachedServer struct {
	mcpSvr       *mcpserver.MCPServer
	httpSvr      *mcpserver.StreamableHTTPServer
	resolver     *tools.Resolver
	nodeTypes    []*node.Type
	propertyDefs []*node.PropertyDef
	builtAt      time.Time
	epoch        string
}

// Handler is the MCP HTTP entry point. It caches a per-user MCP server
// that knows about the user's accessible NodeTypes.
type Handler struct {
	nodeSvc            *service.NodeService
	nodes              node.Repository
	reader             node.Reader
	nodeTypes          node.TypeRepository
	propertyDefs       node.PropertyDefRepository
	relationships      node.RelationshipRepository
	relationshipLister node.RelationshipBatchLister
	members            org.MemberRepository
	users              user.Repository
	search             tools.SearchBinding
	epochs             MetadataEpochReader
	recorder           audit.Recorder

	mu    sync.RWMutex
	cache map[uuid.UUID]*cachedServer
}

// Deps bundles the dependencies for the MCP handler.
type Deps struct {
	NodeSvc            *service.NodeService
	Nodes              node.Repository
	Reader             node.Reader
	NodeTypes          node.TypeRepository
	PropertyDefs       node.PropertyDefRepository
	Relationships      node.RelationshipRepository
	RelationshipLister node.RelationshipBatchLister
	Members            org.MemberRepository
	Users              user.Repository
	// Search runs ranked search for tack_search. A binding without a runner
	// keeps the fixed unavailable response.
	Search tools.SearchBinding
	// Epochs reads the metadata epochs that decide whether a cached tool
	// server still matches stored metadata. With a nil reader, the cache
	// checks only the server lifetime.
	Epochs MetadataEpochReader
	// AuditRecorder is the audit recorder of the runtime graph that owns this
	// handler. The tool wrapper and the resource handlers record their events
	// with it. With a nil recorder, the handler refuses each state-changing
	// tool call and each resource read that must record an event.
	AuditRecorder audit.Recorder
}

// NewHandler creates the MCP handler for the supplied services.
//
// Each user has a separate entry in the MCP server cache.
//
//	Effect: Two users can see different tool lists.
func NewHandler(dependencies Deps) *Handler {
	return &Handler{
		nodeSvc:            dependencies.NodeSvc,
		nodes:              dependencies.Nodes,
		reader:             dependencies.Reader,
		nodeTypes:          dependencies.NodeTypes,
		propertyDefs:       dependencies.PropertyDefs,
		relationships:      dependencies.Relationships,
		relationshipLister: dependencies.RelationshipLister,
		members:            dependencies.Members,
		users:              dependencies.Users,
		search:             dependencies.Search,
		epochs:             dependencies.Epochs,
		recorder:           dependencies.AuditRecorder,
		cache:              make(map[uuid.UUID]*cachedServer),

		mu: sync.RWMutex{},
	}
}

// ServeHTTP serves MCP requests for the authenticated user.
//
// ServeHTTP rejects requests without a user ID before reading metadata.
//
//	Missing user ID -> HTTP 401
func (h *Handler) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	ctx, span := telemetry.StartSpan(
		request.Context(),
		"mcp.http.request",
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(
			attribute.String("http.route", "/mcp"),
			attribute.String("http.request.method", request.Method),
		),
	)
	defer span.End()

	log := telemetry.L(ctx)

	userID, ok := auth.UserID(ctx)
	if !ok {
		span.SetStatus(codes.Error, "unauthenticated")
		http.Error(writer, `{"error":"unauthenticated"}`, http.StatusUnauthorized)

		return
	}

	ctx = telemetry.WithTraceLogger(ctx, slog.String("user_id", userID.String()))
	metadata, err := readMCPRequestMetadata(request)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "read_request_body_failed")
		http.Error(writer, `{"error":"invalid request body"}`, http.StatusBadRequest)

		return
	}

	// Preserve the JSON-RPC ID and session ID in the request context.
	// Create idempotency uses both to identify retries (TACK-476).
	ctx = tools.WithMCPRequestMetadata(ctx, metadata)
	ctx = tools.WithAuditRecorder(ctx, h.recorder)
	span.SetAttributes(attribute.String("enduser.id", userID.String()))

	// Every request requires membership, including requests using cached
	// servers. Resolvers reject foreign nodes, and the tool wrapper rejects
	// results without a successful membership check. Auth middleware usually
	// supplies memberships from its lookup (TACK-503). If that lookup failed,
	// this handler retries it and rejects the request if membership remains
	// unavailable.
	orgIDs, attached := auth.OrgMembership(ctx)
	if !attached {
		orgIDs, err = h.members.ListOrgIDsForUser(ctx, userID)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "list_org_ids_failed")
			log.Error("mcp: list org ids", "err", err)
			http.Error(writer, `{"error":"membership unavailable"}`, http.StatusInternalServerError)

			return
		}

		ctx = auth.WithOrgMembership(ctx, orgIDs)
	}

	request = request.WithContext(ctx)

	cache, err := h.userServer(ctx, span, userID, orgIDs)
	if err != nil {
		metadataUnavailable(writer, span, err)

		return
	}

	cache.httpSvr.ServeHTTP(writer, request)
}
