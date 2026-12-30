package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sort"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

func normalizeListFilters(
	ctx context.Context,
	binding NodeTypeBinding,
	nodeType *node.Type,
	orgID uuid.UUID,
	scopeID uuid.UUID,
	raw json.RawMessage,
) ([]node.PropertyMatch, error) {
	filters, err := parseProps(raw)
	if err != nil {
		failure := fmt.Errorf("invalid filters payload: %w", err)
		slog.ErrorContext(ctx, "mcp.filters_invalid", slog.Any("err", errors.Unwrap(failure)))

		return nil, failure
	}

	filters, err = normalizeFilterAliases(ctx, binding, nodeType, orgID, filters)
	if err != nil {
		return nil, err
	}

	filters, err = normalizePropertyCommandReferences(
		ctx,
		binding,
		nodeType,
		orgID,
		scopeID,
		filters,
	)
	if err != nil {
		return nil, err
	}

	matches := make([]node.PropertyMatch, 0, len(filters))

	keys := make([]string, 0, len(filters))
	for key := range filters {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	for _, key := range keys {
		matches = append(matches, node.PropertyMatch{PropName: key, Value: filters[key]})
	}

	return matches, nil
}

func normalizeFilterAliases(
	ctx context.Context,
	binding NodeTypeBinding,
	nodeType *node.Type,
	orgID uuid.UUID,
	filters map[string]json.RawMessage,
) (map[string]json.RawMessage, error) {
	if filters == nil || binding.PropertyDefs == nil {
		return filters, nil
	}

	defs, err := binding.PropertyDefs.List(ctx, orgID)
	if err != nil {
		failure := fmt.Errorf("list property defs for filter aliases: %w", err)
		slog.ErrorContext(ctx, "mcp.filter_alias_failed", slog.Any("err", errors.Unwrap(failure)))

		return nil, failure
	}

	normalized := make(map[string]json.RawMessage, len(filters))
	maps.Copy(normalized, filters)

	for _, def := range defs {
		if !node.PropertyAppliesTo(def, nodeType) {
			continue
		}

		alias := referencePropertyAlias(def.Name)
		if alias == def.Name {
			continue
		}

		raw, hasAlias := normalized[alias]
		if !hasAlias {
			continue
		}

		if _, hasCanonical := normalized[def.Name]; hasCanonical {
			failure := fmt.Errorf(
				"filters contain both %q and %q: %w",
				alias,
				def.Name,
				domain.ErrInvalidArgument,
			)
			slog.ErrorContext(
				ctx,
				"mcp.filter_alias_failed",
				slog.Any("err", errors.Unwrap(failure)),
			)

			return nil, failure
		}

		delete(normalized, alias)
		normalized[def.Name] = raw
	}

	return normalized, nil
}
