package foundationdb

// NodeDeleteStore exposes only node deletion from a [NodeStore].
type NodeDeleteStore struct {
	nodes *NodeStore
}

// NewNodeDeleteStore creates a NodeDeleteStore that deletes through nodes.
//
// The store tracks progress across bounded deletion steps.
//
//   - A delete job starts with the root on its stack.
func NewNodeDeleteStore(nodes *NodeStore) *NodeDeleteStore {
	return &NodeDeleteStore{nodes: nodes}
}
