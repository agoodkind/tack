package clispec_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/config"
)

func TestRunAuditedReadSavesTiDBAdmissionBeforeAccess(t *testing.T) {
	configuration := config.Config{SQLBackend: config.SQLBackendTiDB}
	factory := cli.System(&configuration)
	var outbox admissionOutbox
	principal := audit.OperatorPrincipal{
		ID:     uuid.New(),
		Email:  "operator@example.org",
		Name:   "Operator Name",
		Source: "test",
	}
	factory.SetOperatorIdentitySource(admissionSource{principal: principal})
	factory.SetAuditOutbox(&outbox)
	spec := audit.Spec{
		Verb:  "ops.inspect",
		Class: audit.OperationRead,
		Reads: true,
		Targets: func(context.Context, json.RawMessage) ([]audit.Target, error) {
			return []audit.Target{audit.ResourceTarget("tack:inspect")}, nil
		},
		SafeInput: func(input json.RawMessage) (json.RawMessage, error) { return input, nil },
	}
	result, err := clispec.RunAuditedRead(
		t.Context(),
		factory,
		spec,
		json.RawMessage(`{"selection":"private reference"}`),
		func(context.Context) (audit.OperatorReadOutput, error) {
			if len(outbox.events) != 1 {
				t.Fatalf("outbox events before access = %d, want one", len(outbox.events))
			}

			return audit.OperatorReadOutput{Payload: []byte("result")}, nil
		},
	)
	if err != nil || string(result) != "result" {
		t.Fatalf("audited read returned %q, %v", result, err)
	}

	if len(outbox.events) != 1 {
		t.Fatalf("outbox contains %d events after access, want one", len(outbox.events))
	}

	event := outbox.events[0]
	if event.Actor.Email != "" || event.Actor.Name != "" || event.Extra != nil ||
		event.Context.Phase != audit.PhaseAttempt || event.Outcome != audit.OutcomeAttempted ||
		event.Context.Target == nil || event.Context.Target.URI != "tack:inspect" {
		t.Fatalf("unexpected operator admission: %+v", event)
	}
}

type admissionOutbox struct{ events []audit.Event }

func (outbox *admissionOutbox) WriteOutbox(_ context.Context, event audit.Event) error {
	outbox.events = append(outbox.events, event)

	return nil
}

type admissionSource struct{ principal audit.OperatorPrincipal }

func (source admissionSource) Resolve(context.Context) (audit.OperatorPrincipal, error) {
	return source.principal, nil
}
