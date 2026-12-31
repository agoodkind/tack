package datagen

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"goodkind.io/tack/adapters/tidb"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/config"
)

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
	pool := tidbtest.Engine.TiDBPool(t, cfg.DatabaseURL)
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
