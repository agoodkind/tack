package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"goodkind.io/tack/core/telemetry"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

func (s *NodeService) applyCreatePropertyDefaults(
	ctx context.Context,
	orgID uuid.UUID,
	nodeType *node.Type,
	scopeID uuid.UUID,
	props map[string]json.RawMessage,
) error {
	defs, err := s.propertyDefs.List(ctx, orgID)
	if err != nil {
		log := telemetry.L(ctx)
		log.ErrorContext(ctx, "node.defaults.properties_failed", slog.String("err", err.Error()))

		return fmt.Errorf("list property defs for %s defaults: %w", nodeType.TypeKey, err)
	}

	types, err := s.nodeTypes.List(ctx, orgID)
	if err != nil {
		log := telemetry.L(ctx)
		log.ErrorContext(ctx, "node.defaults.types_failed", slog.String("err", err.Error()))

		return fmt.Errorf("list node types for %s defaults: %w", nodeType.TypeKey, err)
	}

	typeIndex := node.BuildTypeIndex(types)

	for _, def := range defs {
		if !node.PropertyAppliesTo(def, nodeType) {
			continue
		}

		if propertyIsPresent(props, def.Name) {
			continue
		}

		if len(def.DefaultValue) > 0 {
			props[def.Name] = append(json.RawMessage(nil), def.DefaultValue...)

			continue
		}

		if def.DefaultReference == nil {
			continue
		}

		targetID, err := s.resolveCreateDefaultReference(ctx, orgID, scopeID, def, typeIndex)
		if err != nil {
			return err
		}

		props[def.Name] = mustRawString(targetID.String())
	}

	for _, def := range defs {
		if !node.PropertyAppliesTo(def, nodeType) || !def.Required {
			continue
		}

		if propertyHasValue(props, def.Name) {
			continue
		}

		return fmt.Errorf(
			"missing required property %q for node type %q: %w",
			def.Name,
			nodeType.TypeKey,
			domain.ErrInvalidArgument,
		)
	}

	return nil
}

func (s *NodeService) resolveCreateDefaultReference(
	ctx context.Context,
	orgID uuid.UUID,
	scopeID uuid.UUID,
	def *node.PropertyDef,
	typeIndex map[string]*node.Type,
) (uuid.UUID, error) {
	defaultReference := def.DefaultReference
	if defaultReference.Scope != node.DefaultReferenceScopeCreateScope {
		log := telemetry.L(ctx)
		log.ErrorContext(
			ctx,
			"node.defaults.scope_invalid",
			slog.String("property", def.Name),
			slog.String("err", domain.ErrInvalidArgument.Error()),
		)

		return uuid.Nil, fmt.Errorf(
			"property %q default reference scope %q: %w",
			def.Name,
			defaultReference.Scope,
			domain.ErrInvalidArgument,
		)
	}

	if scopeID == uuid.Nil {
		return uuid.Nil, fmt.Errorf(
			"property %q default reference requires create scope: %w",
			def.Name,
			domain.ErrInvalidArgument,
		)
	}

	targetType := typeIndex[def.ReferenceTargetTypeKey]
	if targetType == nil {
		return uuid.Nil, fmt.Errorf(
			"property %q target type %q: %w",
			def.Name,
			def.ReferenceTargetTypeKey,
			domain.ErrInvalidArgument,
		)
	}

	if targetType.Reference.Strategy != node.ReferenceScopedProperty {
		return uuid.Nil, fmt.Errorf(
			"property %q target type %q reference strategy %q: %w",
			def.Name,
			targetType.TypeKey,
			targetType.Reference.Strategy,
			domain.ErrInvalidArgument,
		)
	}

	propName := strings.TrimSpace(targetType.Reference.Property)
	if propName == "" {
		return uuid.Nil, fmt.Errorf(
			"property %q target type %q reference property is empty: %w",
			def.Name,
			targetType.TypeKey,
			domain.ErrInvalidArgument,
		)
	}

	return s.resolveDefaultScopedPropertyReference(
		ctx,
		orgID,
		scopeID,
		targetType,
		propName,
		defaultReference.Reference,
	)
}
