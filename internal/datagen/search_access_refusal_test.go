package datagen

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/adapters/mcp/tools"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/runtime"
	"goodkind.io/tack/internal/testenv"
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
	t.Setenv("TACK_SQL_BACKEND", config.SQLBackendTiDB)
	t.Setenv("DATABASE_URL", testenv.TiDB(t))
	t.Setenv("FDB_CLUSTER_FILE", clusterFile)
	cursorKey := configureUncontactedSearch(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	cfg.AuditKafkaBrokers, cfg.AuditWriterDSN, cfg.AuditAllowUnrecorded = "", "", true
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

// requireUnknownBearerRejected checks that tools/list and tack_search return
// HTTP 401 for an unknown bearer token. It requires isAuthorizationRefusal to
// accept the tack_search refusal and refused to fail on the tools/list error.
func requireUnknownBearerRejected(t *testing.T, run searchRun, token, entry string) {
	t.Helper()
	ctx := t.Context()
	_, listErr := run.driver.searchEntryArgument(ctx, token)
	if !isAuthenticationRejection(listErr) {
		t.Fatalf("tools/list with an unknown bearer token = %v, want HTTP 401", listErr)
	}
	_, searchErr := callSearch(
		ctx,
		run.driver,
		SearchIdentities{Titles: NewSearchTitles(), Resolve: nil},
		token,
		entry,
		accessPhrase,
		"",
	)
	if !isAuthenticationRejection(searchErr) || !isAuthorizationRefusal(searchErr, entry) {
		t.Fatalf(
			"tack_search with an unknown bearer token = %v, want an accepted HTTP 401",
			searchErr,
		)
	}
	if err := run.refused(ctx, token, entry, ""); err == nil {
		t.Fatal("refused passed for an unknown bearer token without a successful tools/list read")
	}
}

// requireNoOrganizationRefusal removes actor 1 from its only organization.
// The member schema requires workspace_reference; the schema of a caller with
// no organization requires _reference. refused must read each name from
// tools/list, and the caller with no organization must be refused.
func requireNoOrganizationRefusal(
	t *testing.T,
	cfg *config.Config,
	run searchRun,
	workspace WorkspaceIdentity,
) {
	t.Helper()
	ctx := t.Context()
	actor := workspace.Actors[1]
	if argument, err := run.driver.searchEntryArgument(
		ctx,
		actor.Token,
	); err != nil || argument != memberEntryArgument {
		t.Fatalf(
			"member tack_search entry argument = %q, %v, want %q",
			argument,
			err,
			memberEntryArgument,
		)
	}
	pool := testenv.TiDBPool(t, cfg.DatabaseURL)
	if err := tidb.NewOrgMemberRepo(pool).RemoveMember(
		withTestMutation(t, ctx),
		workspace.OrgID,
		actor.UserID,
	); err != nil {
		t.Fatalf("remove member %s: %v", actor.UserID, err)
	}
	if argument, err := run.driver.searchEntryArgument(
		ctx,
		actor.Token,
	); err != nil || argument != entryArgumentSuffix {
		t.Fatalf(
			"no-organization tack_search entry argument = %q, %v, want %q",
			argument,
			err,
			entryArgumentSuffix,
		)
	}
	if err := run.refused(ctx, actor.Token, workspace.Slug, ""); err != nil {
		t.Fatalf("refused for a caller with no organization = %v, want nil", err)
	}
}

// configureUncontactedSearch enables public search on uncontactedSearchEndpoint
// with a generated CA and cursor key.
func configureUncontactedSearch(t *testing.T) []byte {
	t.Helper()
	caPath := filepath.Join(t.TempDir(), "opensearch-ca.pem")
	if err := os.WriteFile(caPath, generatedCA(t), 0o600); err != nil {
		t.Fatalf("write search CA: %v", err)
	}
	cursorKey := make([]byte, 32)
	if _, err := rand.Read(cursorKey); err != nil {
		t.Fatalf("generate cursor key: %v", err)
	}
	settings := map[string]string{
		"ENV":                            "production",
		"OPENSEARCH_ENDPOINT":            uncontactedSearchEndpoint,
		"OPENSEARCH_CA":                  caPath,
		"OPENSEARCH_USERNAME":            "tack",
		"OPENSEARCH_PASSWORD":            "unused",
		"OPENSEARCH_PUBLIC_ENABLED":      "true",
		"OPENSEARCH_CURSOR_KEY":          base64.StdEncoding.EncodeToString(cursorKey),
		"OPENSEARCH_SHARDS":              "1",
		"OPENSEARCH_ROUTING_SHARDS":      "24",
		"OPENSEARCH_REPLICAS":            "0",
		"AUTH_MEMBERSHIP_CACHE_LIFETIME": "0s",
		"AUTH_TOKEN_CACHE_LIFETIME":      "0s",
	}
	for name, value := range settings {
		t.Setenv(name, value)
	}
	return cursorKey
}

// generatedCA returns one self-signed CA certificate in PEM form.
func generatedCA(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	now := clock.Now()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "tack datagen test CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	certificate, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create CA certificate: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: certificate,
	})
}
