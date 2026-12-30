package tools

import "goodkind.io/tack/core/domain/node"

func multiParentTypes() (
	*node.Type,
	*node.Type,
	*node.Type,
	*node.Type,
	*node.Type,
) {
	workspaceType := &node.Type{
		TypeKey:   "workspace",
		Slug:      "workspace",
		Name:      "Workspace",
		Features:  node.Features{node.FeatureIsEntryPoint, node.FeatureIsScope},
		Reference: node.ReferenceConfig{Strategy: node.ReferenceDirectProperty, Property: "slug"},
	}
	projectType := &node.Type{
		TypeKey:      "project",
		Slug:         "project",
		Name:         "Project",
		CanLiveUnder: []string{"workspace"},
		Features:     node.Features{node.FeatureIsScope},
		Reference: node.ReferenceConfig{
			Strategy: node.ReferenceDirectProperty,
			Property: "identifier",
		},
	}
	issueType := &node.Type{
		TypeKey:      "issue",
		Slug:         "issue",
		Name:         "Issue",
		CanLiveUnder: []string{"project"},
		Reference: node.ReferenceConfig{
			Strategy: node.ReferenceScopedSequence,
			Property: "sequence",
		},
		ReferenceTemplates: []node.ReferenceTemplate{sequenceTemplate()},
	}
	epicType := &node.Type{
		TypeKey:      "epic",
		Slug:         "epic",
		Name:         "Epic",
		CanLiveUnder: []string{"project"},
		Reference: node.ReferenceConfig{
			Strategy: node.ReferenceScopedSequence,
			Property: "sequence",
		},
		ReferenceTemplates: []node.ReferenceTemplate{sequenceTemplate()},
	}
	commentType := &node.Type{
		TypeKey:      "comment",
		Slug:         "comment",
		PluralSlug:   "comments",
		Name:         "Comment",
		CanLiveUnder: []string{"issue", "epic"},
		Reference:    node.ReferenceConfig{Strategy: node.ReferenceUUIDOnly},
	}

	return workspaceType, projectType, issueType, epicType, commentType
}
