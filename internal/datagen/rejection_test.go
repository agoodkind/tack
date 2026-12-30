package datagen

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/adapters/mcp/tools"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/runtime"
	"goodkind.io/tack/testenv"
)

const (
	// searchRefusalSeed is the fixed seed of TestRefusedRejectsNonAuthorizationToolError.
	// The integration package uses 538_000_001 to 538_000_003.
	searchRefusalSeed = 538_000_004
	// malformedSearchCursor fails cursor decoding in tack_search before the
	// search service runs.
	malformedSearchCursor = "not-a-search-cursor"
	// invalidCursorProblem is the tack_search problem text for a cursor that
	// does not decode.
	invalidCursorProblem = "cursor is invalid"
	// uncontactedSearchEndpoint configures public search. No engine listens
	// here. The malformed cursor fails before any engine request.
	uncontactedSearchEndpoint = "https://[::1]:9"
	// memberEntryArgument is the tack_search entry argument that the seeded
	// workspace metadata advertises to a member.
	memberEntryArgument = "workspace_reference"
)

// TestRefusedRejectsNonAuthorizationToolError checks refused through the real
// MCP handler with public search enabled. It requires refused to reject the
// "cursor is invalid" tool error from a member's malformed cursor. It also
// checks an unknown bearer token and a caller without an organization.
func TestRefusedRejectsNonAuthorizationToolError(t *testing.T) {
	ctx := t.Context()
	clusterFile := testenv.FoundationDB(t)
	stores, err := fdbadapter.NewStores(clusterFile, 5*time.Second)
	if err != nil {
		t.Fatalf("open FoundationDB stores: %v", err)
	}
	if err := stores.EnableRevisionAudit(ctx); err != nil {
		t.Fatalf("enable revision audit: %v", err)
	}
	t.Setenv("DATABASE_URL", tidbtest.Engine.TiDB(t))
	t.Setenv("FDB_CLUSTER_FILE", clusterFile)
	cursorKey := configureUncontactedSearch(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	cfg.AuditKafkaBrokers, cfg.AuditAllowUnrecorded = "", true
	graph, err := runtime.BuildGraph(ctx, cfg)
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	t.Cleanup(graph.Close)
	scale, err := ParseScale(searchVerificationScale)
	if err != nil {
		t.Fatalf("parse scale: %v", err)
	}
	operation, err := audit.NewMutationOperation(
		audit.Actor{
			Type:          audit.ActorSystem,
			ID:            uuid.New(),
			Email:         "",
			Name:          "datagen test",
			SessionID:     "",
			IP:            "",
			UserAgent:     "",
			RequestID:     "",
			APITokenLabel: "",
		},
		audit.SourceSystem,
		"datagen-test",
	)
	if err != nil {
		t.Fatalf("audit.NewMutationOperation failed to create the audit operation: %v", err)
	}
	bootstrapContext, err := audit.WithMutationContext(ctx, operation)
	if err != nil {
		t.Fatalf(
			"audit.WithMutationContext failed to attach the audit operation to the context: %v",
			err,
		)
	}
	identities, err := BootstrapIdentities(bootstrapContext, cfg, searchRefusalSeed, scale)
	if err != nil {
		t.Fatalf("bootstrap identities: %v", err)
	}
	workspace := identities.Workspaces[0]
	member := workspace.Actors[0].Token
	run := searchRun{
		driver:  NewDriver(graph, false, searchRefusalSeed),
		token:   member,
		entry:   workspace.Slug,
		limits:  searchLimits{MaxResults: 0, MaxResponseBytes: 0},
		fixture: searchFixture{},
		phrases: searchPhrases{},
		pages:   graph,
	}
	_, callErr := callSearch(
		ctx,
		run.driver,
		SearchIdentities{Titles: NewSearchTitles(), Resolve: nil},
		member,
		workspace.Slug,
		accessPhrase,
		malformedSearchCursor,
	)
	var toolError *toolCallError
	if !errors.As(
		callErr,
		&toolError,
	) || !strings.Contains(toolError.message, invalidCursorProblem) {
		t.Fatalf(
			"member search with a malformed cursor = %v, want the tool error %q",
			callErr,
			invalidCursorProblem,
		)
	}
	if err := run.refused(ctx, member, workspace.Slug, malformedSearchCursor); err == nil {
		t.Fatalf(
			"refused accepted the tool error %q as an authorization refusal",
			invalidCursorProblem,
		)
	}
	if err := run.requireExpiredSession(ctx, accessPhrase, malformedSearchCursor); err == nil {
		t.Fatal("expiry verification accepted a malformed cursor")
	}
	missingCursor := tools.NewSearchCursorCodec(cursorKey).Encode(uuid.New(), 0)
	if err := run.requireExpiredSession(ctx, accessPhrase, missingCursor); err != nil {
		t.Fatalf("expiry verification rejected an absent session: %v", err)
	}
	requireUnknownBearerRejected(t, run, identities.BogusToken, workspace.Slug)
	requireNoOrganizationRefusal(t, cfg, run, workspace)
}
