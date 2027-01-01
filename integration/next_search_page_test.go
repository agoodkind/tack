package integration

import (
	"testing"

	"github.com/google/uuid"
)

// callEverySearchPage follows each cursor until a page omits the cursor.
// It alternates between harnesses when the caller supplies more than one.
func callEverySearchPage(t *testing.T, query string, harnesses ...*MCPHarness) searchPages {
	t.Helper()
	pages := searchPages{IDs: []uuid.UUID{}, Cursors: []string{}}
	cursor := ""

	for number := range 10_000 {
		page := callSearch(t, harnesses[number%len(harnesses)], query, cursor)
		pages.IDs = append(pages.IDs, page.IDs...)
		if page.Complete {
			return pages
		}

		pages.Cursors = append(pages.Cursors, page.Cursor)
		cursor = page.Cursor
	}

	t.Fatalf("search %q did not complete within 10000 pages", query)

	return pages
}

// requireExactlyOnce requires every expected ID once and no other ID.
func requireExactlyOnce(t *testing.T, got, expected []uuid.UUID) {
	t.Helper()

	seen := make(map[uuid.UUID]int, len(got))
	for _, id := range got {
		seen[id]++
	}

	for _, id := range expected {
		if seen[id] != 1 {
			t.Fatalf("node %s returned %d times, want once", id, seen[id])
		}
	}

	if len(got) != len(expected) {
		t.Fatalf("search returned %d results, want %d", len(got), len(expected))
	}
}

// requireCorpusOnce requires every expected ID once and no other ID except
// the caller's entry-point node. It accepts the entry-point node at most once
// because semantic ranking can return that searchable node for any query.
func requireCorpusOnce(t *testing.T, got, expected []uuid.UUID, entryID uuid.UUID) {
	t.Helper()

	corpus := make([]uuid.UUID, 0, len(got))
	for _, id := range got {
		if id != entryID {
			corpus = append(corpus, id)
		}
	}

	if entryCount := len(got) - len(corpus); entryCount > 1 {
		t.Fatalf("entry-point node %s returned %d times, want at most once", entryID, entryCount)
	}

	requireExactlyOnce(t, corpus, expected)
}
