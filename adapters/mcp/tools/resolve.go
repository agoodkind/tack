package tools

import (
	"strings"

	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/domain/org"
)

// ScopeLevel describes one level of the hierarchy between the entry point
// and a leaf type. Slug is the type-derived MCP command token, not a node
// address.
type ScopeLevel struct {
	TypeKey   string
	Slug      string
	ParamName string // e.g. "project_reference"
}

// Resolver translates human-readable references (workspace address,
// project reference, sequence references) into node UUIDs, using only the
// generic primitives.
type Resolver struct {
	nodes   node.Repository
	reader  node.Reader
	members org.MemberRepository

	entryPointTypeKey string
	entryPointSlug    string
	// entryPointRefProp is the property name used to look up the entry point
	// by human-readable reference (e.g. "slug" for workspace types with
	// ReferenceDirectProperty strategy). Empty when the entry point type does
	// not declare a direct address property.
	entryPointRefProp string
	scopeChain        []ScopeLevel
	sequenceTypeKeys  []string
	typeIndex         map[string]*node.Type
	setterReferences  map[string]string
}

// NewResolver indexes node types for reference lookups.
//
// The resolver uses reference metadata to select a lookup strategy.
//
//	Example reference: ENG-42
func NewResolver(
	nodes node.Repository,
	reader node.Reader,
	members org.MemberRepository,
	nodeTypes []*node.Type,
) *Resolver {
	resolver := &Resolver{
		nodes:             nodes,
		reader:            reader,
		members:           members,
		entryPointTypeKey: "",
		entryPointSlug:    "",
		entryPointRefProp: "",
		scopeChain:        nil,
		sequenceTypeKeys:  nil,
		typeIndex:         nil,
		setterReferences:  nil,
	}

	resolver.typeIndex = node.BuildTypeIndex(nodeTypes)
	for _, nodeType := range nodeTypes {
		if nodeType.Features.Has(node.FeatureIsEntryPoint) {
			resolver.entryPointTypeKey = nodeType.TypeKey
			resolver.entryPointSlug = strings.ToLower(nodeType.Slug)
			resolver.entryPointRefProp = nodeType.Reference.DirectAddressProperty()
		}

		if nodeType.Features.Has(node.FeatureHasSequenceID) {
			resolver.sequenceTypeKeys = append(resolver.sequenceTypeKeys, nodeType.TypeKey)
		}
	}

	// Build default (longest) scope chain below the entry point.
	for _, nodeType := range nodeTypes {
		chain := resolver.ScopeChainForType(nodeType)
		if len(chain) > len(resolver.scopeChain) {
			resolver.scopeChain = chain
		}
	}

	return resolver
}

// EntryPointParamName returns the input key for the entry point.
//
// The entry point slug determines the parameter prefix.
//
//	workspace -> workspace_reference
func (r *Resolver) EntryPointParamName() string {
	return r.entryPointSlug + referenceParamSuffix
}

// ScopeChainForType returns the ordered scope levels from the entry point
// down to (but not including) nodeType. Returns nil when nodeType sits
// directly under the entry point.
//
// The chain excludes the requested type itself.
//
//	Direct child of the entry point -> nil
func (r *Resolver) ScopeChainForType(nodeType *node.Type) []ScopeLevel {
	var chain []ScopeLevel

	current := nodeType
	for len(current.CanLiveUnder) > 0 {
		parentKey := current.CanLiveUnder[0]
		parent := r.typeIndex[parentKey]
		if parent == nil {
			break
		}

		if parent.Features.Has(node.FeatureIsEntryPoint) {
			break
		}

		chain = append(
			chain,
			ScopeLevel{
				TypeKey:   parent.TypeKey,
				Slug:      strings.ToLower(parent.Slug),
				ParamName: strings.ToLower(parent.Slug) + referenceParamSuffix,
			},
		)
		current = parent
	}

	// Reverse so top-down.
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}

	return chain
}
