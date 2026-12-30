package foundationdb

// NodeDeleteStore exposes only node deletion from a [NodeStore].
type NodeDeleteStore struct {
	nodes *NodeStore
}

// NewNodeDeleteStore creates a NodeDeleteStore that deletes through nodes.
func NewNodeDeleteStore(nodes *NodeStore) *NodeDeleteStore {
	return &NodeDeleteStore{nodes: nodes}
}
