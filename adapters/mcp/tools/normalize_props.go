package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

func mustRawString(value string) json.RawMessage {
	return service.MustRawString(value)
}

// normalizeCreateProps normalizes create properties and resolves the
// parent ID. It also returns the property definitions it loaded.
func normalizeCreateProps(
	ctx context.Context,
	binding NodeTypeBinding,
	nodeType *node.Type,
	orgID uuid.UUID,
	scopeID uuid.UUID,
	props map[string]json.RawMessage,
) (map[string]json.RawMessage, uuid.UUID, []*node.PropertyDef, error) {
	defs, err := binding.PropertyDefs.List(ctx, orgID)
	if err != nil {
		return nil, uuid.Nil, nil, loggedNormalizeError(ctx, nodeType, "create", err)
	}

	command, err := service.CompileCreatePropertyCommand(
		ctx,
		defs,
		binding.Resolver.typeIndex,
		nodeType,
		orgID,
		scopeID,
		props,
		func(
			ctx context.Context,
			orgID uuid.UUID,
			scopeID uuid.UUID,
			targetType *node.Type,
			ref string,
		) (uuid.UUID, error) {
			return resolveReferenceProp(ctx, binding.Resolver, orgID, scopeID, targetType, ref)
		},
	)
	if err != nil {
		return nil, uuid.Nil, nil, loggedNormalizeError(ctx, nodeType, "create", err)
	}

	if command == nil {
		return nil, scopeID, defs, nil
	}

	return command.Props, scopeID, defs, nil
}

// normalizeUpdateProps normalizes update properties for the existing node.
// It also returns the property definitions it loaded.
func normalizeUpdateProps(
	ctx context.Context,
	binding NodeTypeBinding,
	nodeType *node.Type,
	existing *node.View,
	props map[string]json.RawMessage,
) (map[string]json.RawMessage, []*node.PropertyDef, error) {
	if existing == nil {
		return nil, nil, domain.ErrNotFound
	}

	scopeID := uuidProp(existing, scopeIDField)
	if scopeID == uuid.Nil {
		parent, err := readParent(ctx, binding.Reader, existing)
		if err != nil {
			return nil, nil, err
		}

		if parent != nil {
			scopeID = parent.ID
		}
	}

	defs, err := binding.PropertyDefs.List(ctx, existing.OrgID)
	if err != nil {
		return nil, nil, loggedNormalizeError(ctx, nodeType, "update", err)
	}

	command, err := service.CompileUpdatePropertyCommand(
		ctx,
		defs,
		binding.Resolver.typeIndex,
		nodeType,
		existing.OrgID,
		scopeID,
		props,
		func(
			ctx context.Context,
			orgID uuid.UUID,
			scopeID uuid.UUID,
			targetType *node.Type,
			ref string,
		) (uuid.UUID, error) {
			return resolveReferenceProp(ctx, binding.Resolver, orgID, scopeID, targetType, ref)
		},
	)
	if err != nil {
		return nil, nil, loggedNormalizeError(ctx, nodeType, "update", err)
	}

	if command == nil {
		return nil, defs, nil
	}

	return command.Props, defs, nil
}

// loggedNormalizeError logs a refused property command and wraps its
// cause.
func loggedNormalizeError(
	ctx context.Context,
	nodeType *node.Type,
	command string,
	err error,
) error {
	slog.WarnContext(
		ctx,
		"node.props_refused",
		slog.String("node_type", nodeType.TypeKey),
		slog.String("command", command),
		slog.String("err", err.Error()),
	)

	return fmt.Errorf("normalize %s %s properties: %w", nodeType.TypeKey, command, err)
}
