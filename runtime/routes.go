package runtime

import (
	"context"
	"expvar"
	"net/http"

	mcpadapter "goodkind.io/tack/adapters/mcp"
)

// Route pairs an HTTP route pattern with its handler.
type Route struct {
	Pattern string
	Handler http.Handler
}

// NewRoutes creates an [http.ServeMux] and registers every [RouteTable]
// entry on it.
//
// The route table includes the health check and the MCP handler.
//
//	"/healthz"
func NewRoutes(requests *mcpadapter.RequestRecorder, mcpRoute, health http.Handler) *http.ServeMux {
	mux := http.NewServeMux()

	for _, route := range RouteTable(requests, mcpRoute, health) {
		mux.Handle(route.Pattern, route.Handler)
	}

	return mux
}

// RouteTable returns the server's HTTP route patterns and handlers.
//
// It uses mcpRoute for MCP requests and records requests to unmatched
// paths.
//
//	"/mcp"
func RouteTable(requests *mcpadapter.RequestRecorder, mcpRoute, health http.Handler) []Route {
	return []Route{
		{Pattern: "/mcp", Handler: mcpRoute},
		{Pattern: "/mcp/", Handler: mcpRoute},
		{Pattern: "/healthz", Handler: requests.Health(health)},
		// Local monitoring reads the expvar counters at /debug/vars without authentication.
		// Bind the server to localhost when the counters must remain private.
		{Pattern: "/debug/vars", Handler: expvar.Handler()},
		{Pattern: "/", Handler: requests.UnknownRoute()},
	}
}

// RouteTable returns the HTTP route patterns and handlers that NewRoutes
// registers for this graph.
//
// Each pattern selects the handler for that request.
//
//	"/healthz"
func (g *Graph) RouteTable() []Route {
	return RouteTable(g.Requests, g.MCPRoute, g.healthHandler())
}

func (g *Graph) healthHandler() http.Handler {
	return NewHealthHandler(map[string]func(context.Context) error{
		g.accounts.databaseName: g.pingSQL,
		"fdb":                   g.PingFoundationDB,
	})
}
