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

// PropertyCommand contains canonical property data.
type PropertyCommand struct {
	Props map[string]json.RawMessage
}

// ReferenceResolver resolves a user-facing reference string to a canonical
// node UUID.
type ReferenceResolver func(
	ctx context.Context,
	orgID uuid.UUID,
	scopeID uuid.UUID,
	targetType *node.Type,
	ref string,
) (uuid.UUID, error)

// CompileCreatePropertyCommand canonicalizes user-facing property input for
// create.
//
// A create request can supply a string property.
//
//	{"priority":"high"}
func CompileCreatePropertyCommand(
	ctx context.Context,
	defs []*node.PropertyDef,
	typeIndex map[string]*node.Type,
	nodeType *node.Type,
	orgID uuid.UUID,
	scopeID uuid.UUID,
	props map[string]json.RawMessage,
	resolveReference ReferenceResolver,
) (*PropertyCommand, error) {
	compiled, err := compilePropertyCommand(
		ctx,
		defs,
		typeIndex,
		nodeType,
		orgID,
		scopeID,
		props,
		resolveReference,
	)
	if err != nil {
		return nil, err
	}

	return &PropertyCommand{Props: compiled}, nil
}

// CompileUpdatePropertyCommand canonicalizes property input for update.
//
// The command operates on the properties in the update.
//
//	{"priority":"low"}
func CompileUpdatePropertyCommand(
	ctx context.Context,
	defs []*node.PropertyDef,
	typeIndex map[string]*node.Type,
	nodeType *node.Type,
	orgID uuid.UUID,
	scopeID uuid.UUID,
	props map[string]json.RawMessage,
	resolveReference ReferenceResolver,
) (*PropertyCommand, error) {
	compiled, err := compilePropertyCommand(
		ctx,
		defs,
		typeIndex,
		nodeType,
		orgID,
		scopeID,
		props,
		resolveReference,
	)
	if err != nil {
		return nil, err
	}

	return &PropertyCommand{Props: compiled}, nil
}

func compilePropertyCommand(
	ctx context.Context,
	defs []*node.PropertyDef,
	typeIndex map[string]*node.Type,
	nodeType *node.Type,
	orgID uuid.UUID,
	scopeID uuid.UUID,
	props map[string]json.RawMessage,
	resolveReference ReferenceResolver,
) (map[string]json.RawMessage, error) {
	if props == nil {
		return nil, nil
	}

	compiled, err := canonicalizePropertyCommandKeys(nodeType, defs, props)
	if err != nil {
		return nil, err
	}

	for _, def := range defs {
		if !node.PropertyAppliesTo(def, nodeType) || def.ReferenceTargetTypeKey == "" ||
			def.Type != node.PropertyTypeUUID {
			continue
		}

		raw, present := compiled[def.Name]
		if !present || len(raw) == 0 || string(raw) == "null" {
			continue
		}

		targetType := typeIndex[def.ReferenceTargetTypeKey]
		if targetType == nil {
			return nil, fmt.Errorf(
				"properties.%s target type %q: %w",
				def.Name,
				def.ReferenceTargetTypeKey,
				domain.ErrInvalidArgument,
			)
		}

		ref, ok := rawString(raw)
		if !ok || strings.TrimSpace(ref) == "" {
			return nil, fmt.Errorf(
				"properties.%s must be a node reference string: %w",
				def.Name,
				domain.ErrInvalidArgument,
			)
		}

		targetID, err := resolveReference(ctx, orgID, scopeID, targetType, ref)
		if err != nil {
			log := telemetry.L(ctx)
			log.ErrorContext(
				ctx,
				"node.property.resolve_failed",
				slog.String("property", def.Name),
				slog.String("err", err.Error()),
			)

			return nil, fmt.Errorf("properties.%s %q: %w", def.Name, ref, domain.ErrInvalidArgument)
		}

		compiled[def.Name] = mustRawString(targetID.String())
	}

	return compiled, nil
}

func mustRawString(value string) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		slog.Error("node.property.encode_failed", slog.String("err", err.Error()))
	}

	return raw
}

// MustRawString encodes a string as a JSON value.
//
// The encoder quotes the text and escapes embedded quotation marks.
//
//	"Alpha"
func MustRawString(value string) json.RawMessage {
	return mustRawString(value)
}
