package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// CreateInput supplies the arguments for Create. Create writes Relationships
// (assigned_to, labeled_with, etc.) in the same FDB transaction as the node.
type CreateInput struct {
	// ParentID is the direct container and target of the implicit child_of edge.
	// Defaults to ScopeID when zero.
	ParentID uuid.UUID
	// ScopeID is the resolved scope-bearing ancestor. For an issue this is
	// the project, even when ParentID is a deeper container like an epic.
	// Used to allocate sequence numbers so identifiers stay project-wide.
	// Defaults to ParentID when zero.
	ScopeID       uuid.UUID
	NodeTypeKey   string
	Name          string
	Props         map[string]json.RawMessage
	Relationships []*node.Relationship
	ActorID       uuid.UUID
	// IdempotencyKey is optional. When non-empty, Create checks whether a
	// previous successful call stamped this key under the same org. A hit
	// short-circuits and returns the existing node with Existed=true. A miss
	// stamps the key as part of the create transaction.
	IdempotencyKey         string
	IdempotencyFingerprint string
	IdempotencySource      string
}

// CreateResult is the outcome of Create. View is always populated; Existed
// is true when an idempotency-key match short-circuited the create.
type CreateResult struct {
	View    *node.View
	Existed bool
}

// Create writes a new node plus its initial relationships. A primary
// reference template can declare the property generated from its derived
// counter key.
//
// When IdempotencyKey is non-empty, Create first looks up an existing
// (orgID, key) record. If a node already exists under that key, Create
// returns it with CreateResult.Existed=true and performs no writes. If no
// record exists, Create stamps the key alongside the new node.
//
//	issue -> project
func (s *NodeService) Create(ctx context.Context, input CreateInput) (*CreateResult, error) {
	ctx, span := telemetry.StartSpan(
		ctx,
		"service.node.create",
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(attribute.String("node.type", input.NodeTypeKey)),
	)
	defer span.End()
	ctx = telemetry.WithTraceLogger(ctx, slog.String("node_type", input.NodeTypeKey))
	log := telemetry.L(ctx)

	input = normalizeCreateInput(input)
	orgID, err := s.resolveOrgFromParent(ctx, input.ParentID)
	if err != nil {
		return nil, err
	}

	existingResult, err := s.lookupExistingCreate(ctx, log, orgID, input)
	if err != nil {
		return nil, err
	}

	if existingResult != nil {
		return existingResult, nil
	}

	_, schema, err := s.readMutationSnapshot(ctx, orgID, input.ParentID)
	if err != nil {
		return nil, err
	}

	nodeType := schema.Types[input.NodeTypeKey]
	if nodeType == nil {
		return nil, fmt.Errorf("node type %q: %w", input.NodeTypeKey, domain.ErrNotFound)
	}

	nodeID := uuid.Must(uuid.NewV7())
	plan, err := s.createPlan(ctx, log, orgID, nodeID, nodeType, schema, input)
	if err != nil {
		return nil, err
	}

	receipt, err := s.nodes.ApplyMutation(ctx, *plan)
	if err != nil {
		log.ErrorContext(
			ctx,
			"node.create_failed",
			slog.String("node_type", nodeType.TypeKey),
			slog.String("node_id", nodeID.String()),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("create node: %w", err)
	}

	view, err := s.committedView(ctx, receipt.NodeID)
	if err != nil {
		return nil, err
	}

	if receipt.NodeID != nodeID {
		return &CreateResult{View: view, Existed: true}, nil
	}

	s.createDefaultChildren(ctx, log, nodeType, nodeID, input.ActorID)

	log.InfoContext(
		ctx,
		"node.Create",
		slog.String("node_id", nodeID.String()),
		slog.String("node_type", nodeType.TypeKey),
	)

	return &CreateResult{View: view, Existed: false}, nil
}
