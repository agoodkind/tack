package search

type rankSort [rankSortValues]map[string]sortOptions

type sortOptions struct {
	Order string `json:"order"`
}

// OpenSearch breaks score ties by node ID, then by each document's
// position within the search snapshot.
var rankSortOrder = rankSort{
	{"_score": {Order: "desc"}},
	{nodeIDField: {Order: "asc"}},
	{"_shard_doc": {Order: "asc"}},
}
