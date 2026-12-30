package tools

import (
	"fmt"
	"strings"

	"goodkind.io/tack/core/domain/node"
)

func listToolDescription(
	nodeType *node.Type,
	plural string,
	route scopeRoute,
	epParam string,
	resolver *Resolver,
) string {
	slug := strings.ToLower(nodeType.Slug)
	if !route.hasLevels() {
		return fmt.Sprintf(
			"Lists %s in a workspace. Pass %s with the workspace reference from "+
				"tack_list_workspaces. Optional filters apply exact property matches. "+
				"Use this before tack_get_%s when you need all %s in that workspace.",
			plural,
			epParam,
			slug,
			plural,
		)
	}

	if len(route.Leaves) > 0 {
		requiredText := strings.Join(append([]string{epParam}, route.requiredParams()...), ", ")

		return fmt.Sprintf(
			"Lists %s in %s. Pass %s and exactly one of %s. Optional filters apply exact property matches.",
			plural,
			leafScopeText(route, resolver),
			requiredText,
			strings.Join(route.leafParamNames(), ", "),
		)
	}

	chain := route.Chain
	deepestScope := chain[len(chain)-1]
	scopeType := scopeTypeName(deepestScope, resolver)
	scopeText := scopeTypeNameText(scopeType, deepestScope)
	scopeHint := fmt.Sprintf("the %s reference", scopeText)
	if scopeExample := referenceExample(scopeReference(scopeType)); scopeExample != "" {
		scopeHint = fmt.Sprintf("%s, for example %s", scopeHint, scopeExample)
	}

	return fmt.Sprintf(
		"Lists %s in a %s. For a %s queue, pass %s and %s with %s. Optional "+
			"filters apply exact property matches such as state or priority. Use "+
			"this before tack_get_%s when you need all %s in that %s.",
		plural,
		scopeText,
		scopeText,
		epParam,
		deepestScope.ParamName,
		scopeHint,
		slug,
		plural,
		scopeText,
	)
}

func createToolDescription(
	nt *node.Type,
	route scopeRoute,
	epParam string,
	resolver *Resolver,
) string {
	typeName := strings.ToLower(nt.Name)
	if !route.hasLevels() {
		return fmt.Sprintf(
			"Creates %s %s in a workspace. Discover %s with tack_list_workspaces "+
				"before calling this tool. Do not guess repo, org, or project names.",
			indefiniteArticle(typeName),
			typeName,
			epParam,
		)
	}

	if len(route.Leaves) > 0 {
		requiredText := strings.Join(append([]string{epParam}, route.requiredParams()...), ", ")

		return fmt.Sprintf(
			"Creates %s %s in %s. Pass %s and exactly one of %s. Discover %s with "+
				"tack_list_workspaces before calling this tool. Do not guess repo, "+
				"org, or project names.",
			indefiniteArticle(typeName),
			typeName,
			leafScopeText(route, resolver),
			requiredText,
			strings.Join(route.leafParamNames(), ", "),
			epParam,
		)
	}

	chain := route.Chain
	deepestScope := chain[len(chain)-1]
	scopeType := scopeTypeName(deepestScope, resolver)
	scopeText := scopeTypeNameText(scopeType, deepestScope)

	return fmt.Sprintf(
		"Creates %s %s in a %s. Discover %s with tack_list_workspaces and %s "+
			"with tack_list_%s or tack_describe_%s before calling this tool. Do "+
			"not guess repo, org, or project names.",
		indefiniteArticle(typeName),
		typeName,
		scopeText,
		epParam,
		deepestScope.ParamName,
		pluralSlug(scopeType, deepestScope),
		resolver.entryPointSlug,
	)
}
