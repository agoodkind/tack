package tools

import (
	"fmt"
	"strings"

	"goodkind.io/tack/core/domain/node"
)

// leafScopeText names the alternative parents for tool descriptions, for
// example "an issue or epic".
func leafScopeText(route scopeRoute, resolver *Resolver) string {
	names := make([]string, 0, len(route.Leaves))
	for _, leaf := range route.Leaves {
		names = append(names, scopeTypeNameText(scopeTypeName(leaf.Level, resolver), leaf.Level))
	}

	joined := strings.Join(names, " or ")

	return indefiniteArticle(names[0]) + " " + joined
}

func indefiniteArticle(word string) string {
	if word == "" {
		return "a"
	}

	switch word[0] {
	case 'a', 'e', 'i', 'o', 'u':
		return "an"
	default:
		return "a"
	}
}

func entryPointFieldDescription(resolver *Resolver) string {
	return resolver.entryPointSlug + " reference used as the MCP entry point."
}

func scopeFieldDescription(level ScopeLevel, resolver *Resolver) string {
	scopeType := scopeTypeName(level, resolver)
	scopeText := scopeTypeNameText(scopeType, level)
	example := referenceExample(scopeReference(scopeType))
	if example == "" {
		return scopeText + " reference used to choose the scope."
	}

	return fmt.Sprintf("%s reference used to choose the scope, for example %s.", scopeText, example)
}

func scopeTypeName(level ScopeLevel, resolver *Resolver) *node.Type {
	if resolver == nil || resolver.typeIndex == nil {
		return nil
	}

	return resolver.typeIndex[level.TypeKey]
}

func scopeTypeNameText(nt *node.Type, level ScopeLevel) string {
	if nt != nil && nt.Slug != "" {
		return strings.ToLower(nt.Slug)
	}

	return level.Slug
}

func pluralSlug(nt *node.Type, level ScopeLevel) string {
	if nt != nil && nt.PluralSlug != "" {
		return strings.ToLower(nt.PluralSlug)
	}

	slug := scopeTypeNameText(nt, level)

	return slug + "s"
}

func scopeReference(nodeType *node.Type) node.ReferenceConfig {
	if nodeType == nil {
		return node.ReferenceConfig{
			Strategy: "",
			Property: "",
		}
	}

	return nodeType.Reference
}

func referenceExample(reference node.ReferenceConfig) string {
	switch reference.Strategy {
	case node.ReferenceUUIDOnly:
		return ""
	case node.ReferenceDirectProperty:
		return "TACK"
	case node.ReferenceScopedSequence:
		return "TACK-65"
	case node.ReferenceScopedProperty:
		return "PROJECT::Name"
	default:
		return ""
	}
}
