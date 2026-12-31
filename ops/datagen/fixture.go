package datagen

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/domain/org"
	"goodkind.io/tack/core/service"
)

//go:embed search_phrases.json
var searchPhrasesJSON []byte

// semanticPair is one query and the node text it must rank.
type semanticPair struct {
	Query string `json:"query"`
	Text  string `json:"text"`
}

// searchPhrases is the fixed search fixture text.
type searchPhrases struct {
	Semantic          []semanticPair `json:"semantic"`
	Distractors       []string       `json:"distractors"`
	FinalPage         string         `json:"final_page"`
	Filler            string         `json:"filler"`
	Excluded          string         `json:"excluded"`
	ExcludedVisible   string         `json:"excluded_visible"`
	EditBefore        string         `json:"edit_before"`
	EditAfter         string         `json:"edit_after"`
	Deleted           string         `json:"deleted"`
	Continuation      string         `json:"continuation"`
	CreatedThroughMCP string         `json:"created_through_mcp"`
	Warning           warningPhrases `json:"warning"`
	Relevance         probePhrases   `json:"relevance_probe"`
}

func loadSearchPhrases(ctx context.Context) (searchPhrases, error) {
	var phrases searchPhrases
	if err := json.Unmarshal(searchPhrasesJSON, &phrases); err != nil {
		return searchPhrases{}, loggedError(ctx, "qa datagen: decode search phrases", err)
	}
	return phrases, nil
}

// searchFixture is one generated opaque node type under one entry node. The
// type and both property names are UUID-derived. Search behavior depends
// only on their stored declarations.
type searchFixture struct {
	stores      *fdbadapter.Stores
	members     org.MemberRepository
	nodes       *service.NodeService
	orgID       uuid.UUID
	entryID     uuid.UUID
	typeKey     string
	includedKey string
	excludedKey string
	titles      *SearchTitles
}

// opaqueKey returns a lowercase identifier with a label prefix and no
// product meaning.
func opaqueKey(label string) string {
	return label + strings.ReplaceAll(uuid.Must(uuid.NewV7()).String(), "-", "")[20:]
}
