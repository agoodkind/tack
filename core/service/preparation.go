package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"strconv"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func normalizeCreateInput(input CreateInput) CreateInput {
	if input.ScopeID == uuid.Nil {
		input.ScopeID = input.ParentID
	}

	if input.ParentID == uuid.Nil {
		input.ParentID = input.ScopeID
	}

	return input
}

func (s *NodeService) prepareCreateProps(
	ctx context.Context,
	log *slog.Logger,
	orgID uuid.UUID,
	nodeType *node.Type,
	input CreateInput,
) (map[string]json.RawMessage, error) {
	if err := refuseManagedProps(ctx, nodeType, "create", input.Props); err != nil {
		return nil, err
	}

	props, err := s.copyCreateProps(ctx, log, orgID, nodeType, input)
	if err != nil {
		return nil, err
	}

	if err := s.applyCreatePropertyDefaults(
		ctx,
		orgID,
		nodeType,
		input.ScopeID,
		props,
	); err != nil {
		return nil, err
	}

	if err := s.validateCreateProps(ctx, orgID, nodeType, props); err != nil {
		return nil, err
	}

	return props, nil
}

func (s *NodeService) copyCreateProps(
	ctx context.Context,
	log *slog.Logger,
	orgID uuid.UUID,
	nodeType *node.Type,
	input CreateInput,
) (map[string]json.RawMessage, error) {
	const managedPropertyCount = 2
	props := make(map[string]json.RawMessage, len(input.Props)+managedPropertyCount)
	maps.Copy(props, input.Props)
	stampUUIDCreateProp(props, "scope_id", input.ScopeID)
	if err := s.allocateCreateSequence(
		ctx,
		log,
		orgID,
		nodeType,
		input.ScopeID,
		props,
	); err != nil {
		return nil, err
	}

	return props, nil
}

func stampUUIDCreateProp(props map[string]json.RawMessage, name string, id uuid.UUID) {
	if id == uuid.Nil {
		return
	}

	props[name] = json.RawMessage(strconv.Quote(id.String()))
}

func (s *NodeService) allocateCreateSequence(
	ctx context.Context,
	log *slog.Logger,
	orgID uuid.UUID,
	nodeType *node.Type,
	scopeID uuid.UUID,
	props map[string]json.RawMessage,
) error {
	if scopeID == uuid.Nil {
		return nil
	}

	template := nodeType.PrimaryReferenceTemplate()
	if template == nil || template.Generated == "" {
		// Migration fallback: a type with no template keeps the legacy
		// feature-flag numbering until the seed writes templates. The slice
		// that seeds templates retires this path along with AllocateSequence.
		return s.allocateLegacySequence(ctx, log, orgID, nodeType, scopeID, props)
	}

	scopeRefs, err := s.scopeRefsFor(ctx, orgID, scopeID)
	if err != nil {
		return err
	}

	counterKey, err := template.CounterKey(node.ReferenceRenderInput{
		NodeTypeKey: nodeType.TypeKey,
		Props:       props,
		ScopeRefs:   scopeRefs,
	})
	if err != nil {
		wrapped := fmt.Errorf("derive counter key for node type %q: %w", nodeType.TypeKey, err)
		log.ErrorContext(
			ctx,
			"node.create.counter_key_failed",
			slog.String("node_type", nodeType.TypeKey),
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	sequenceID, err := s.nodes.AllocateSequenceByKey(ctx, orgID, counterKey)
	if err != nil {
		wrapped := fmt.Errorf("allocate sequence for counter %q: %w", counterKey, err)
		log.ErrorContext(
			ctx,
			"node.create.allocate_sequence_failed",
			slog.String("node_type", nodeType.TypeKey),
			slog.String("counter_key", counterKey),
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	props[template.Generated] = json.RawMessage(strconv.FormatInt(sequenceID, 10))

	return nil
}

// allocateLegacySequence is the pre-template numbering path, kept only until
// the seed declares templates on the sequence-bearing types. It stamps the
// literal "sequence" property from the (org, scope, type) counter exactly as
// before templates existed.
func (s *NodeService) allocateLegacySequence(
	ctx context.Context,
	log *slog.Logger,
	orgID uuid.UUID,
	nodeType *node.Type,
	scopeID uuid.UUID,
	props map[string]json.RawMessage,
) error {
	if !nodeType.Features.Has(node.FeatureHasSequenceID) {
		return nil
	}

	sequenceID, err := s.nodes.AllocateSequence(ctx, orgID, scopeID, nodeType.TypeKey)
	if err != nil {
		wrapped := fmt.Errorf(
			"allocate legacy sequence for node type %q in scope %s: %w",
			nodeType.TypeKey,
			scopeID,
			err,
		)
		log.ErrorContext(
			ctx,
			"node.create.allocate_sequence_failed",
			slog.String("node_type", nodeType.TypeKey),
			slog.String("scope_id", scopeID.String()),
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	props["sequence"] = json.RawMessage(strconv.FormatInt(sequenceID, 10))

	return nil
}
