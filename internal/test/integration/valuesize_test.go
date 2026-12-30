package integration

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/node"
	"goodkind.io/tack/internal/service"
)

const oversizedDescriptionBytes = domain.FoundationDBValueLimit + 1024

// TestNodeValueTooLargeCreateUpdateAndFallback verifies TACK-524 acceptance
// criteria: oversized creates fail before persistence with a typed
// ValueTooLargeError, oversized updates preserve prior state, and a direct
// FoundationDB error 2103 bypassing node preflight translates to the same
// typed error.
func TestNodeValueTooLargeCreateUpdateAndFallback(t *testing.T) {
	env := SetupTestEnv(t)
	actorID := uuid.Must(uuid.NewV7())
	projectID := createTestProject(t, env)
	bigDescription, _ := json.Marshal(strings.Repeat("x", oversizedDescriptionBytes))

	_, createErr := env.NodeSvc.Create(
		env.Ctx,
		service.CreateInput{
			ParentID:    projectID,
			ScopeID:     projectID,
			NodeTypeKey: "issue",
			Name:        "Oversized create",
			ActorID:     actorID,
			Props:       map[string]json.RawMessage{"description": bigDescription},
		},
	)
	requireValueTooLarge(t, createErr, "node", true)

	existingID := createTestIssue(t, env, projectID, "Valid initial issue")
	beforeView, err := env.Stores.Views.Get(env.Ctx, existingID)
	if err != nil || beforeView == nil {
		t.Fatalf("read initial issue view: %v", err)
	}

	_, updateErr := env.NodeSvc.Update(
		env.Ctx,
		service.UpdateInput{
			NodeID:  existingID,
			ActorID: actorID,
			Props:   map[string]json.RawMessage{"description": bigDescription},
		},
	)
	requireValueTooLarge(t, updateErr, "node", true)

	afterView, err := env.Stores.Views.Get(env.Ctx, existingID)
	if err != nil || afterView == nil {
		t.Fatalf("read issue view after rejected update: %v", err)
	}

	if afterView.Name != beforeView.Name {
		t.Fatalf(
			"view name changed from %q to %q after rejected update",
			beforeView.Name,
			afterView.Name,
		)
	}

	targetID := createTestIssue(t, env, projectID, "Relationship target")
	fallbackErr := env.Stores.Relationships.Add(
		env.Ctx,
		&node.Relationship{
			OrgID:        env.OrgID,
			SourceID:     existingID,
			RelationType: "relates_to",
			TargetID:     targetID,
			CreatedBy:    actorID,
			Props:        map[string]json.RawMessage{"payload": bigDescription},
		},
	)
	requireValueTooLarge(t, fallbackErr, "value", false)
}

func requireValueTooLarge(t *testing.T, err error, wantKind string, requireActual bool) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected ValueTooLargeError (%s), got nil", wantKind)
	}

	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("error %v does not wrap domain.ErrInvalidArgument", err)
	}

	var sizeErr *domain.ValueTooLargeError
	if !errors.As(err, &sizeErr) {
		t.Fatalf("error %T (%v) does not wrap *domain.ValueTooLargeError", err, err)
	}

	if sizeErr.RecordKind != wantKind {
		t.Fatalf("RecordKind = %q, want %q", sizeErr.RecordKind, wantKind)
	}

	if sizeErr.LimitBytes != domain.FoundationDBValueLimit {
		t.Fatalf("LimitBytes = %d, want %d", sizeErr.LimitBytes, domain.FoundationDBValueLimit)
	}

	if requireActual && sizeErr.ActualBytes <= domain.FoundationDBValueLimit {
		t.Fatalf("ActualBytes = %d, want > %d", sizeErr.ActualBytes, domain.FoundationDBValueLimit)
	}
}
