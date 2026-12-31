package datagen

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"
)

const (
	searchItemPrefix   = "- "
	searchFieldPrefix  = "  - "
	searchTypeField    = "  - Type: "
	searchTitleQuote   = "`"
	printedReference   = "- Reference: `"
	printedType        = "- Type: `"
	searchKeySeparator = "\x00"
	// searchShortenedSuffix ends a value that search shortened to fit the
	// response byte budget.
	searchShortenedSuffix = "…"
	searchTitleShared     = "search returned the result %q of type %q, which names more than one registered node"
	searchTitleUnmatched  = "search returned the result %q of type %q, which matches no recorded node"
)

// errSearchResultUnresolved reports a result that the resolver cannot match
// to a node.
var errSearchResultUnresolved = errors.New("search result identifies no node")

// SearchItem records the printed title and node type of one search result.
// Search uses the node's declared reference as its title, or its name when
// the node type does not declare a reference.
type SearchItem struct {
	Title    string
	NodeType string
}

// SearchResolver resolves a result that the title registry did not match.
// It returns a real node ID or an error when it cannot resolve the result.
type SearchResolver func(context.Context, SearchItem) (uuid.UUID, error)

// SearchIdentities pairs a title and node type registry with an optional
// resolver for unmatched search results.
type SearchIdentities struct {
	Titles  *SearchTitles
	Resolve SearchResolver
}

// IDs returns each item's node ID in response order without changing
// Titles.
//
// IDs calls Resolve each time an item does not match Titles. IDs fails when
// a title and node type match multiple recorded nodes, when an unmatched
// result lacks a resolver, or when Resolve returns an error.
//
//	["01950000-0000-7000-8000-000000000001"]
func (i SearchIdentities) IDs(ctx context.Context, items []SearchItem) ([]uuid.UUID, error) {
	nodeIDs := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		nodeID, found, err := i.Titles.lookup(item)
		if err != nil {
			return nil, err
		}
		if !found {
			if i.Resolve == nil {
				return nil, fmt.Errorf(searchTitleUnmatched, item.Title, item.NodeType)
			}
			nodeID, err = i.Resolve(ctx, item)
			if err != nil {
				return nil, loggedError(
					ctx,
					fmt.Sprintf(
						"qa datagen: resolve search result %q of type %q",
						item.Title,
						item.NodeType,
					),
					err,
				)
			}
		}
		nodeIDs = append(nodeIDs, nodeID)
	}
	return nodeIDs, nil
}

// SearchTitles maps recorded title and node type pairs to node IDs.
type SearchTitles struct {
	mutex  sync.Mutex
	ids    map[string]uuid.UUID
	shared map[string]bool
}

// NewSearchTitles creates an empty title and node type registry.
//
// The first registration links a title and node type to one node ID.
//
//	SearchItem{Title: "QA-42", NodeType: "issue"}
func NewSearchTitles() *SearchTitles {
	return &SearchTitles{
		mutex:  sync.Mutex{},
		ids:    map[string]uuid.UUID{},
		shared: map[string]bool{},
	}
}

// Add records the node ID for item's title and node type.
//
// It marks the pair as shared when another node ID already uses it.
//
//	Title: "QA-42"
//	NodeType: "issue"
func (s *SearchTitles) Add(item SearchItem, nodeID uuid.UUID) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	key := searchItemKey(item)
	if existing, found := s.ids[key]; found && existing != nodeID {
		s.shared[key] = true
	}
	s.ids[key] = nodeID
}

// lookup matches item's title and node type to a recorded node ID. It tries
// shortenedID when the exact pair does not match and returns an error when
// the exact pair matches multiple nodes.
func (s *SearchTitles) lookup(item SearchItem) (uuid.UUID, bool, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	key := searchItemKey(item)
	if s.shared[key] {
		return uuid.Nil, false, fmt.Errorf(searchTitleShared, item.Title, item.NodeType)
	}
	if nodeID, found := s.ids[key]; found {
		return nodeID, true, nil
	}
	nodeID, found := s.shortenedID(item)
	return nodeID, found, nil
}
