package tools

import "strings"

const referenceParamSuffix = "_reference"

func (r *Resolver) entryPointReference(args argMap) (string, bool) {
	return requireString(args, r.EntryPointParamName())
}

func (r *Resolver) entryPointRequiredMessage() string {
	return r.EntryPointParamName() + " is required"
}

func entryPointSchemaFields(resolver *Resolver) []schemaField {
	return []schemaField{
		{
			Name: resolver.EntryPointParamName(),
			Type: schemaString,
			Desc: entryPointFieldDescription(resolver),
			Enum: nil,
		},
	}
}

func scopeReferenceFields(level ScopeLevel, resolver *Resolver) []schemaField {
	return []schemaField{
		{
			Name: level.ParamName,
			Type: schemaString,
			Desc: scopeFieldDescription(level, resolver),
			Enum: nil,
		},
	}
}

func requireScopeReference(args argMap, level ScopeLevel) (string, bool) {
	return requireString(args, level.ParamName)
}

func optionalScopeReference(args argMap, level ScopeLevel) string {
	return optionalString(args, level.ParamName)
}

func scopeReferenceRequiredMessage(level ScopeLevel) string {
	return level.ParamName + " is required"
}

func scopeParamNames(chain []ScopeLevel) []string {
	names := make([]string, 0, len(chain))
	for _, level := range chain {
		names = append(names, level.ParamName)
	}

	return names
}

func typeReferenceParamName(nodeTypeToken string) string {
	return strings.ToLower(nodeTypeToken) + referenceParamSuffix
}

// SetterReference returns a setter's node reference parameter.
//
// It returns an empty string when the per-user server did not register the
// tool as a reference setter.
//
// Example:
//
//	parameter := resolver.SetterReference("tack_set_issue_state")
//	fmt.Println(parameter) // "issue_reference"
func (r *Resolver) SetterReference(tool string) string {
	return r.setterReferences[tool]
}
