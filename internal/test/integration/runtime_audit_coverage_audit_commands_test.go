//go:build runtimeaudit

package integration_test

import (
	"testing"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
	"goodkind.io/tack/testenv"
)

// addAuditCommandCases adds audit command cases with their expected audit verbs
// and outcomes.
func addAuditCommandCases(cases map[string]coverageCase) {
	reader := func(t *testing.T, env *coverageEnv) func(*config.Config) {
		ledger, brokers, topic := tidbtest.Engine.TiDB(t), testenv.Kafka(t), env.ledger.stack.topic
		return func(cfg *config.Config) {
			cfg.AuditReaderDSN, cfg.AuditKafkaBrokers, cfg.AuditKafkaTopic = ledger, brokers, topic
		}
	}
	cases["command ops audit consumer-offsets"] = withReadCheck(
		commandCase(
			audit.VerbOpsAuditConsumerOffsets,
			audit.OutcomeAttempted,
			func(t *testing.T, env *coverageEnv) commandInput {
				return commandInput{
					args:      []string{"ops", "audit", "consumer-offsets"},
					configure: reader(t, env),
					outbox:    nil,
				}
			},
		),
		audit.VerbOpsAuditConsumerOffsets,
		audit.OutcomeAttempted,
		fixedReadExpectation("audit/consumer-offsets"),
	)
	cases["command ops audit dlq inspect"] = commandCase(
		audit.VerbOpsAuditDLQInspect,
		audit.OutcomeAttempted,
		func(t *testing.T, env *coverageEnv) commandInput {
			return commandInput{
				args:      []string{"ops", "audit", "dlq", "inspect"},
				configure: reader(t, env),
				outbox:    nil,
			}
		},
	)
	cases["command ops audit dlq replay"] = commandCase(
		audit.VerbOpsAuditDLQReplay,
		audit.OutcomeAttempted,
		func(t *testing.T, env *coverageEnv) commandInput {
			return commandInput{
				args:      []string{"ops", "audit", "dlq", "replay", "--limit", "1"},
				configure: reader(t, env),
				outbox:    nil,
			}
		},
	)
	cases["command ops audit manifest-parts"] = commandCase(
		audit.VerbAuditRead,
		audit.OutcomeAttempted,
		func(t *testing.T, env *coverageEnv) commandInput {
			return commandInput{
				args: []string{
					"ops",
					"audit",
					"manifest-parts",
					"--org",
					uuid.Must(uuid.NewV7()).String(),
					"--event-id",
					uuid.Must(uuid.NewV7()).String(),
				},
				configure: reader(t, env),
				outbox:    nil,
			}
		},
	)
}

// addAuthCommandCases adds token creation, listing, and revocation cases with
// their expected audit verbs and outcomes.
func addAuthCommandCases(cases map[string]coverageCase) {
	cases["command ops auth token-create"] = commandCase(
		audit.VerbOpsAuthTokenCreate,
		audit.OutcomeAttempted,
		func(t *testing.T, env *coverageEnv) commandInput {
			return commandInput{
				args: []string{
					"ops",
					"auth",
					"token-create",
					"--email",
					env.userEmail(t),
					"--label",
					"coverage",
				},
				configure: nil,
				outbox:    nil,
			}
		},
	)
	cases["command ops auth token-list"] = withReadCheck(
		commandCase(
			audit.VerbOpsAuthTokenList,
			audit.OutcomeAttempted,
			func(t *testing.T, env *coverageEnv) commandInput {
				if _, output, err := env.command(
					t,
					nil,
					"ops",
					"auth",
					"token-create",
					"--email",
					env.userEmail(t),
					"--label",
					"coverage-list",
				); err != nil {
					t.Fatalf(
						"Token creation failed; the listing case requires an existing token: %v\n%s",
						err,
						output,
					)
				}
				return commandInput{
					args:      []string{"ops", "auth", "token-list", "--email", env.userEmail(t)},
					configure: nil,
					outbox:    nil,
				}
			},
		),
		audit.VerbOpsAuthTokenList,
		audit.OutcomeAttempted,
		func(t *testing.T, env *coverageEnv) readExpectation {
			tokens, err := tidb.NewTokenRepo(env.admin).List(t.Context(), env.server.userID)
			if err != nil || len(tokens) == 0 {
				t.Fatalf(
					"Token lookup failed or returned an empty list; the test requires at least one token for user %s: %d %v",
					env.server.userID,
					len(tokens),
					err,
				)
			}
			uris := make([]string, 0, len(tokens))
			for _, stored := range tokens {
				uris = append(uris, audit.APIAccessURIPrefix+stored.ID.String())
			}
			return readExpectation{
				target:     referenceTarget("auth/token-list"),
				input:      "",
				items:      uris,
				contains:   false,
				itemPrefix: "",
				absent:     []string{env.userEmail(t)},
				skipItems:  false,
			}
		},
	)
	cases["command ops auth token-revoke"] = commandCase(
		audit.VerbOpsAuthTokenRevoke,
		audit.OutcomeAttempted,
		func(t *testing.T, env *coverageEnv) commandInput {
			if _, output, err := env.command(
				t,
				nil,
				"ops",
				"auth",
				"token-create",
				"--email",
				env.userEmail(t),
				"--label",
				"coverage-revoke",
			); err != nil {
				t.Fatalf(
					"Token creation failed; the revocation case requires an existing token: %v\n%s",
					err,
					output,
				)
			}
			tokens, err := tidb.NewTokenRepo(env.admin).List(t.Context(), env.server.userID)
			if err != nil || len(tokens) == 0 {
				t.Fatalf(
					"Token lookup failed or returned an empty list; the test requires at least one token for user %s: %d %v",
					env.server.userID,
					len(tokens),
					err,
				)
			}
			return commandInput{
				args:      []string{"ops", "auth", "token-revoke", "--id", tokens[0].ID.String()},
				configure: nil,
				outbox:    nil,
			}
		},
	)
}

// userEmail reads the current test user's email address from TiDB.
func (env *coverageEnv) userEmail(t *testing.T) string {
	t.Helper()
	current, err := tidb.NewUserRepo(env.admin).GetByID(t.Context(), env.server.userID)
	if err != nil {
		t.Fatalf(
			"User lookup failed; the command case requires the email address for user %s: %v",
			env.server.userID,
			err,
		)
	}
	return current.Email
}
