//go:build runtimeaudit

package integration_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

func topLevelRead(
	verb audit.Verb,
	args func(t *testing.T, env *topLevelEnv) []string,
) topLevelCase {
	current := topLevelCommand(verb, audit.OutcomeAttempted, args)
	current.finalRead = true
	return current
}

func topLevelCommand(
	verb audit.Verb,
	outcome audit.Outcome,
	args func(t *testing.T, env *topLevelEnv) []string,
) topLevelCase {
	return topLevelCase{
		run: func(t *testing.T, env *topLevelEnv) uuid.UUID {
			current := args(t, env)
			operatorID, output, err := env.run(t, current...)
			if err != nil {
				t.Fatalf(
					"The command failed; the test requires a successful exit for arguments %v: %v\n%s",
					current,
					err,
					output,
				)
			}
			return operatorID
		},
		verb:    verb,
		outcome: outcome,
	}
}

func (env *topLevelEnv) window() []string {
	now := time.Now().UTC()
	return []string{
		"--org",
		env.orgID.String(),
		"--oldest",
		now.Add(-time.Hour).Format(time.RFC3339),
		"--latest",
		now.Add(time.Hour).Format(time.RFC3339),
	}
}

func exportArgs(command ...string) func(*testing.T, *topLevelEnv) []string {
	return func(t *testing.T, env *topLevelEnv) []string {
		return slices.Concat(
			command,
			env.window(),
			[]string{"--out", filepath.Join(t.TempDir(), "bundle")},
		)
	}
}

func verifyArgs(command ...string) func(*testing.T, *topLevelEnv) []string {
	return func(t *testing.T, env *topLevelEnv) []string {
		bundle := filepath.Join(t.TempDir(), "bundle")
		if _, output, err := env.run(
			t,
			slices.Concat(
				[]string{"audit", "export"},
				env.window(),
				[]string{"--out", bundle},
			)...,
		); err != nil {
			t.Fatalf(
				"Audit export failed; the verification case requires an exported bundle: %v\n%s",
				err,
				output,
			)
		}
		return slices.Concat(command, []string{"--bundle", bundle})
	}
}

func keyArgs(command ...string) func(*testing.T, *topLevelEnv) []string {
	return func(t *testing.T, _ *topLevelEnv) []string {
		return slices.Concat(command, []string{filepath.Join(t.TempDir(), "generated.pem")})
	}
}

func fixedArgs(command ...string) func(*testing.T, *topLevelEnv) []string {
	return func(*testing.T, *topLevelEnv) []string { return command }
}

func topLevelCases() map[string]topLevelCase {
	serve := func(args ...string) topLevelCase {
		return topLevelCase{
			run: func(t *testing.T, env *topLevelEnv) uuid.UUID {
				return env.runServe(t, args...)
			},
			verb:    audit.VerbServerServe,
			outcome: audit.OutcomeAttempted,
		}
	}
	return map[string]topLevelCase{
		"command tack":       serve(),
		"command tack serve": serve("serve"),
		"command tack-ops migrate": topLevelCommand(
			audit.VerbDatabaseMigrate,
			audit.OutcomeAttempted,
			fixedArgs("migrate"),
		),
		"command tack-ops seed": topLevelCommand(
			audit.VerbBootstrapSeed,
			audit.OutcomeAttempted,
			fixedArgs("seed", "--allow-reseed"),
		),
		"command tack-ops audit export": topLevelCommand(
			audit.VerbAuditExport,
			audit.OutcomeAttempted,
			exportArgs("audit", "export"),
		),
		"command tack-ops audit-export": topLevelCommand(
			audit.VerbAuditExport,
			audit.OutcomeAttempted,
			exportArgs("audit-export"),
		),
		"command tack-ops audit verify": topLevelCommand(
			audit.VerbAuditVerify,
			audit.OutcomeAttempted,
			verifyArgs("audit", "verify"),
		),
		"command tack-ops audit-verify": topLevelCommand(
			audit.VerbAuditVerify,
			audit.OutcomeAttempted,
			verifyArgs("audit-verify"),
		),
		"command tack-ops audit gen-key": topLevelCommand(
			audit.VerbAuditKeyGenerate,
			audit.OutcomeAttempted,
			keyArgs("audit", "gen-key"),
		),
		"command tack-ops gen-audit-key": topLevelCommand(
			audit.VerbAuditKeyGenerate,
			audit.OutcomeAttempted,
			keyArgs("gen-audit-key"),
		),
		"command tack-ops audit signers": topLevelCommand(
			audit.VerbAuditSignersVerified,
			audit.OutcomeAttempted,
			signersArgs,
		),
		"command tack-ops audit query":       topLevelRead(audit.VerbAuditRead, queryArgs),
		"command tack-ops audit get":         topLevelRead(audit.VerbAuditRead, getArgs),
		"command tack-ops audit last-change": topLevelRead(audit.VerbAuditRead, lastChangeArgs),
		"command tack-ops audit redact-actor": topLevelCommand(
			audit.VerbAuditPIIRedacted,
			audit.OutcomeAttempted,
			redactArgs,
		),
	}
}

func signersArgs(*testing.T, *topLevelEnv) []string {
	return []string{"audit", "signers", "--all"}
}

func queryArgs(_ *testing.T, env *topLevelEnv) []string {
	return slices.Concat([]string{"audit", "query"}, env.window())
}

func getArgs(_ *testing.T, env *topLevelEnv) []string {
	return []string{"audit", "get", "--event-id", env.eventID.String()}
}

func lastChangeArgs(_ *testing.T, env *topLevelEnv) []string {
	return slices.Concat(
		[]string{"audit", "last-change", "--entity-id", uuid.Must(uuid.NewV7()).String()},
		env.window(),
	)
}

func redactArgs(_ *testing.T, env *topLevelEnv) []string {
	return []string{
		"audit",
		"redact-actor",
		"--org",
		env.orgID.String(),
		"--actor-id",
		env.actorID.String(),
	}
}
