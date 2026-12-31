package clispec

import (
	"context"
	"errors"
	"strings"
	"testing"

	"goodkind.io/tack/core/audit"
)

func TestRunAuditedInfrastructureRefusesWhenProbeFails(t *testing.T) {
	probe := &auditTestProbe{err: errors.New("probe unavailable")}
	runCount := 0
	err := runAudited(
		context.Background(),
		audit.Spec{Verb: "ops.provision", Mutates: true, CreatesAuditInfrastructure: true},
		testOperatorSource(),
		"",
		true,
		&auditTestOutbox{writeErrors: []error{errors.New("write failed")}},
		probe.Check,
		func(context.Context) error {
			runCount++

			return nil
		},
	)
	if err == nil || runCount != 0 || probe.callCount != 1 {
		t.Fatalf("error = %v, runs = %d, probes = %d", err, runCount, probe.callCount)
	}
}

func TestRunAuditedInfrastructureRefusesWhenProbeIsUnwired(t *testing.T) {
	runCount := 0
	err := runAudited(
		context.Background(),
		audit.Spec{Verb: "ops.provision", Mutates: true, CreatesAuditInfrastructure: true},
		testOperatorSource(),
		"",
		true,
		&auditTestOutbox{writeErrors: []error{errors.New("write failed")}},
		nil,
		func(context.Context) error {
			runCount++

			return nil
		},
	)
	if err == nil || !strings.Contains(err.Error(), "probe is unwired") || runCount != 0 {
		t.Fatalf("error = %v, runs = %d", err, runCount)
	}
}

func TestRunAuditedWithoutInfrastructureNeverProbes(t *testing.T) {
	probe := &auditTestProbe{}
	runCount := 0
	err := runAudited(
		context.Background(),
		audit.Spec{Verb: "ops.test", Mutates: true},
		testOperatorSource(),
		"",
		true,
		&auditTestOutbox{writeErrors: []error{errors.New("write failed")}},
		probe.Check,
		func(context.Context) error {
			runCount++

			return nil
		},
	)
	if err == nil || runCount != 0 || probe.callCount != 0 {
		t.Fatalf("error = %v, runs = %d, probes = %d", err, runCount, probe.callCount)
	}
}

func TestRunAuditedHealthyOutboxNeverProbes(t *testing.T) {
	probe := &auditTestProbe{}
	outbox := &auditTestOutbox{}
	eventsDuringRun := 0
	err := runAudited(
		context.Background(),
		audit.Spec{Verb: "ops.provision", Mutates: true, CreatesAuditInfrastructure: true},
		testOperatorSource(),
		"",
		true,
		outbox,
		probe.Check,
		func(context.Context) error {
			eventsDuringRun = len(outbox.events)

			return nil
		},
	)
	if err != nil || eventsDuringRun != 1 || probe.callCount != 0 || len(outbox.events) != 1 {
		t.Fatalf(
			"error = %v, events during run = %d, probes = %d, events = %d",
			err,
			eventsDuringRun,
			probe.callCount,
			len(outbox.events),
		)
	}

	if outbox.events[0].Outcome != audit.OutcomeAttempted {
		t.Fatalf("outcome = %q, want attempted", outbox.events[0].Outcome)
	}
}

func TestValidateAuditSpecRejectsInfrastructureRead(t *testing.T) {
	err := validateAuditSpec(audit.Spec{
		Verb:                       "ops.test",
		Reads:                      true,
		CreatesAuditInfrastructure: true,
	})
	if err == nil ||
		!strings.Contains(err.Error(), "cannot create audit infrastructure for a read") {
		t.Fatalf("validateAuditSpec error = %v", err)
	}
}
