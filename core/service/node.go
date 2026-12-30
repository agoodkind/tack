package service

import (
	"errors"

	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/domain/org"
)

// NodeService is the single service for CRUD and relationship operations on
// every node type. Behavior is driven by Features on the NodeType
// definition; the service does not inspect type names or carry
// concept-specific fields.
type NodeService struct {
	nodes         node.MutableNodeRepository
	reader        node.Reader
	nodeTypes     node.TypeRepository
	propertyDefs  node.PropertyDefRepository
	relationships node.RelationshipRepository
	deleter       node.Deleter
	members       org.MemberRepository
	memberTargets node.MemberTargetAdder
}

// errMissingMemberDependency is the error that NewNodeService returns when
// it receives a nil member repository or member target adder.
var errMissingMemberDependency = errors.New(
	"service.NewNodeService: the member repository and the member target adder are required",
)

// NewNodeService returns errMissingMemberDependency when members or
// memberTargets is nil, because AddRelationship reads both for a target
// that does not resolve to a node.
//
// An absent membership repository prevents construction.
//
//	errMissingMemberDependency
func NewNodeService(
	nodes node.MutableNodeRepository,
	reader node.Reader,
	nodeTypes node.TypeRepository,
	propertyDefs node.PropertyDefRepository,
	relationships node.RelationshipRepository,
	deleter node.Deleter,
	members org.MemberRepository,
	memberTargets node.MemberTargetAdder,
) (*NodeService, error) {
	if members == nil || memberTargets == nil {
		return nil, errMissingMemberDependency
	}

	return &NodeService{
		nodes:         nodes,
		reader:        reader,
		nodeTypes:     nodeTypes,
		propertyDefs:  propertyDefs,
		relationships: relationships,
		deleter:       deleter,
		members:       members,
		memberTargets: memberTargets,
	}, nil
}
