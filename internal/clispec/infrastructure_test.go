package clispec

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
)

type auditTestProbe struct {
	infrastructure audit.InfrastructureState
	err            error
	callCount      int
}

func (p *auditTestProbe) Check(context.Context) (audit.InfrastructureState, error) {
	p.callCount++

	return p.infrastructure, p.err
}

func TestRunAuditedInfrastructureDefersAfterAuthenticationFailureWhenLoginIsAbsent(t *testing.T) {
	outbox := &auditTestOutbox{
		writeErrors: []error{
			&mysql.MySQLError{Number: mysqlDBAccessDenied, Message: "access denied for database"},
		},
	}
	probe := &auditTestProbe{infrastructure: audit.InfrastructureState{OutboxTableExists: true}}
	runCount := 0
	eventsDuringRun := 0
	var runStartedAt time.Time
	err := runAudited(
		context.Background(),
		audit.Spec{Verb: "ops.provision", Mutates: true, CreatesAuditInfrastructure: true},
		testOperatorSource(),
		"tack-443-deploy-commit",
		true,
		outbox,
		probe.Check,
		func(context.Context) error {
			runCount++
			eventsDuringRun = len(outbox.events)
			runStartedAt = clock.Now().UTC()

			return nil
		},
	)
	if err != nil {
		t.Fatalf("runAudited: %v", err)
	}

	if runCount != 1 || eventsDuringRun != 0 || probe.callCount != 1 || len(outbox.events) != 1 {
		t.Fatalf(
			"runs = %d, events during run = %d, probes = %d, events = %d",
			runCount,
			eventsDuringRun,
			probe.callCount,
			len(outbox.events),
		)
	}

	if outbox.events[0].Outcome != audit.OutcomeAttempted {
		t.Fatalf("outcome = %q, want attempted", outbox.events[0].Outcome)
	}

	var extra operatorEventExtra
	if err := json.Unmarshal(outbox.events[0].Extra, &extra); err != nil {
		t.Fatalf("decode intent extra: %v", err)
	}

	if extra.StartedAt == nil || extra.StartedAt.After(runStartedAt) {
		t.Fatalf("intent start = %v, run start = %s", extra.StartedAt, runStartedAt)
	}

	for _, event := range outbox.events {
		gotCommit, ok := deployCommitOf(t, event)
		if !ok || gotCommit != "tack-443-deploy-commit" {
			t.Fatalf("deploy commit = %q, present = %t", gotCommit, ok)
		}
	}
}

func TestRunAuditedInfrastructureDefersAfterAuthenticationFailureWhenTableIsAbsent(t *testing.T) {
	outbox := &auditTestOutbox{
		writeErrors: []error{
			&mysql.MySQLError{Number: mysqlDBAccessDenied, Message: "access denied for database"},
		},
	}
	probe := &auditTestProbe{infrastructure: audit.InfrastructureState{OperatorLoginExists: true}}
	runCount := 0
	err := runAudited(
		context.Background(),
		audit.Spec{Verb: "ops.provision", Mutates: true, CreatesAuditInfrastructure: true},
		testOperatorSource(),
		"",
		true,
		outbox,
		probe.Check,
		func(context.Context) error {
			runCount++

			return nil
		},
	)
	if err != nil {
		t.Fatalf("runAudited: %v", err)
	}

	if runCount != 1 || probe.callCount != 1 || len(outbox.events) != 1 {
		t.Fatalf(
			"runs = %d, probes = %d, events = %d",
			runCount,
			probe.callCount,
			len(outbox.events),
		)
	}
}

func TestRunAuditedInfrastructureRefusesWhenTableAndLoginExist(t *testing.T) {
	writeErr := &mysql.MySQLError{Number: 1142, Message: "permission denied"}
	probe := &auditTestProbe{
		infrastructure: audit.InfrastructureState{
			OutboxTableExists:   true,
			OperatorLoginExists: true,
		},
	}
	runCount := 0
	err := runAudited(
		context.Background(),
		audit.Spec{Verb: "ops.provision", Mutates: true, CreatesAuditInfrastructure: true},
		testOperatorSource(),
		"",
		true,
		&auditTestOutbox{writeErrors: []error{writeErr}},
		probe.Check,
		func(context.Context) error {
			runCount++

			return nil
		},
	)
	if err == nil || !strings.Contains(err.Error(), writeErr.Message) {
		t.Fatalf("error = %v, want original write error", err)
	}

	if runCount != 0 || probe.callCount != 1 {
		t.Fatalf("runs = %d, probes = %d", runCount, probe.callCount)
	}
}
