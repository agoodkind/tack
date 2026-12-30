// Package foundationdb provides FoundationDB adapters for the generic node,
// property, and relationship stores. No concept-specific stores exist:
// assignments, labels, comments, activity, automation etc. are all expressed
// as Nodes + Relationships in the generic primitives.
package foundationdb

import (
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/searchaccess"
)

// Stores bundles the generic FDB adapters.
type Stores struct {
	db            fdb.Database
	NodeTypes     *NodeTypeStore
	PropertyDefs  *PropertyDefStore
	Nodes         *NodeStore
	Views         *ViewStore
	Relationships *RelationshipStore
	Inspect       *InspectStore
	NodeDeleter   *NodeDeleteStore
	// OpsOutbox reads and clears operator-command audit events.
	OpsOutbox *OpsOutboxStore
}

// NewStores opens FDB once and wires all generic stores to the same
// connection.
//
// transactionTimeout bounds every transaction these stores run; see [Open].
//
//   - The node and view stores can share one database handle.
func NewStores(
	clusterFile string,
	transactionTimeout time.Duration,
) (*Stores, error) {
	db, err := Open(clusterFile, transactionTimeout)
	if err != nil {
		return nil, err
	}

	return newStores(db), nil
}

func newStores(database fdb.Database) *Stores {
	source := processClock{}
	nodes := NewNodeStore(database, source)

	return &Stores{
		db:            database,
		NodeTypes:     NewNodeTypeStore(database, source),
		PropertyDefs:  NewPropertyDefStore(database, source),
		Nodes:         nodes,
		Views:         NewViewStore(database),
		Relationships: NewRelationshipStore(database, source),
		Inspect:       NewInspectStore(database),
		NodeDeleter:   NewNodeDeleteStore(nodes),
		OpsOutbox:     NewOpsOutboxStore(database),
	}
}

// processClock reads the process-wide clock through the clock package
// helpers. Stores use it until UseClock installs an injected clock.
type processClock struct{}

func (processClock) Now() time.Time { return clock.Now() }

func (processClock) Since(start time.Time) time.Duration { return clock.Since(start) }

// UseClock sets the clock that timestamps the search work that node,
// relationship, property definition, and node type writes schedule.
//
// The runtime graph sets its clock once, before the stores serve any
// request.
//
//   - Node and relationship writes can use one test clock.
func (s *Stores) UseClock(source clock.Clock) {
	s.NodeTypes.clock = source
	s.PropertyDefs.clock = source
	s.Nodes.clock = source
	s.Relationships.clock = source
}

// EnableSearchWork turns on search work scheduling in node, relationship,
// property definition, and node type writes.
//
// Callers turn it on only when OPENSEARCH_ENDPOINT is set. Without it,
// those writes store no search work, search access, fanout, or permission
// event key.
//
//   - A node update can now schedule a content refresh.
func (s *Stores) EnableSearchWork() {
	s.NodeTypes.searchWork = true
	s.PropertyDefs.searchWork = true
	s.Nodes.searchWork = true
	s.Relationships.searchWork = true
}

// SearchContent constructs a content reader on the shared FoundationDB
// connection.
//
// The reader checks the revision when it reads a page.
//
//   - A reader can retrieve a page of node text.
func (s *Stores) SearchContent(policies *searchaccess.PolicySet) *NodeContentStore {
	return NewNodeContentStore(s.db, policies)
}

// SearchWork constructs a durable search work store on the shared
// connection.
//
// Workers use this store to claim and complete updates.
//
//   - A worker can claim a content update.
func (s *Stores) SearchWork(source clock.Clock) *SearchWorkStore {
	return NewSearchWorkStore(s.db, source)
}

// SearchAccess constructs an access-state store on the shared connection.
//
// The store compiles access for search workers.
//
//   - A worker can compile access for one node.
func (s *Stores) SearchAccess(policies *searchaccess.PolicySet) *SearchAccessStateStore {
	return NewSearchAccessStateStore(s.db, policies)
}

// SearchPolicySet constructs the production access policy set.
//
// It reads node types through the type-key index and relationships in
// bounded pages.
//
//   - A policy can consult a stored node type.
func (s *Stores) SearchPolicySet() *searchaccess.PolicySet {
	return searchaccess.NewPolicySet(s.Views, s.NodeTypes, s.Relationships)
}

var _ node.Reader = (*ViewStore)(nil)
