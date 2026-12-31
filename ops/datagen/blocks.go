package datagen

import (
	"strings"

	"github.com/google/uuid"
)

// SearchResultItems uses SearchResultBlocks to read each result's title and
// node type in response order.
//
// A result pairs its title with the value of its Type field.
//
//	SearchItem{Title: "QA-42", NodeType: "issue"}
func SearchResultItems(text string) []SearchItem {
	blocks := SearchResultBlocks(text)
	items := make([]SearchItem, 0, len(blocks))
	for _, block := range blocks {
		lines := strings.Split(block, "\n")
		item := SearchItem{
			Title:    unquoteSearchValue(strings.TrimPrefix(lines[0], searchItemPrefix)),
			NodeType: "",
		}
		for _, line := range lines[1:] {
			if nodeType, found := strings.CutPrefix(line, searchTypeField); found {
				item.NodeType = unquoteSearchValue(nodeType)
			}
		}
		items = append(items, item)
	}
	return items
}

// SearchResultBlocks splits a tack_search page into result blocks in
// response order.
//
// Each block contains a title line followed by its field lines.
//
//	[]string{"- QA-42\n  - Type: issue"}
func SearchResultBlocks(text string) []string {
	blocks := make([]string, 0)
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, searchItemPrefix):
			blocks = append(blocks, line)
		case strings.HasPrefix(line, searchFieldPrefix) && len(blocks) > 0:
			blocks[len(blocks)-1] += "\n" + line
		}
	}
	return blocks
}

// SearchItem reads the printed reference and node type from a write
// confirmation.
//
// The printed reference supplies the title used for later lookups.
//
//	SearchItem{Title: "QA-42", NodeType: "issue"}
func (r Result) SearchItem() SearchItem {
	return SearchItem{Title: r.codeField(printedReference), NodeType: r.codeField(printedType)}
}

// codeField returns the code value after marker in the result text.
func (r Result) codeField(marker string) string {
	_, value, found := strings.Cut(r.Text(), marker)
	if !found {
		return ""
	}
	field, _, closed := strings.Cut(value, searchTitleQuote)
	if !closed {
		return ""
	}
	return field
}

// shortenedID removes searchShortenedSuffix from a shortened title and
// finds recorded titles of the same node type that start with that prefix.
// It returns an ID only when those titles identify one node. The caller
// must lock mutex.
func (s *SearchTitles) shortenedID(item SearchItem) (uuid.UUID, bool) {
	prefix, shortened := strings.CutSuffix(item.Title, searchShortenedSuffix)
	if !shortened {
		return uuid.Nil, false
	}
	typeSuffix := searchKeySeparator + item.NodeType
	matched := uuid.Nil
	for key, nodeID := range s.ids {
		if !strings.HasSuffix(key, typeSuffix) || !strings.HasPrefix(key, prefix) {
			continue
		}
		if matched != uuid.Nil && matched != nodeID {
			return uuid.Nil, false
		}
		matched = nodeID
	}
	return matched, matched != uuid.Nil
}

func searchItemKey(item SearchItem) string {
	return item.Title + searchKeySeparator + item.NodeType
}

func unquoteSearchValue(value string) string {
	return strings.TrimSuffix(strings.TrimPrefix(value, searchTitleQuote), searchTitleQuote)
}
