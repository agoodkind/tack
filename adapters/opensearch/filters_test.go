package search

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	searchdomain "goodkind.io/tack/core/domain/search"
)

func TestRankRequestSortOrder(t *testing.T) {
	t.Parallel()

	query := searchdomain.Query{
		Text:   "Terrakube",
		Index:  "pages",
		Access: searchdomain.AccessFilter{Version: "v1", Keys: []string{"workspace"}},
	}
	snapshot := searchdomain.Snapshot{
		Index:       query.Index,
		PITID:       "snapshot",
		QueryTokens: json.RawMessage(`{"terrakube":1}`),
	}
	body, err := encodeRankRequest(query, snapshot, nil, 25, time.Minute)
	if err != nil {
		t.Fatalf("encode first ranked search request: %v", err)
	}

	var request struct {
		Sort []map[string]map[string]string `json:"sort"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatalf("decode ranked search request: %v", err)
	}

	want := []map[string]map[string]string{
		{"_score": {"order": "desc"}},
		{"node_id": {"order": "asc"}},
		{"_shard_doc": {"order": "asc"}},
	}
	if !reflect.DeepEqual(request.Sort, want) {
		t.Fatalf("ranked search sort = %v, want %v", request.Sort, want)
	}
}
