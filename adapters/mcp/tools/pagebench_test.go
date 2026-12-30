package tools

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

func BenchmarkRenderSearchPage25(b *testing.B) {
	orgID := uuid.Must(uuid.NewV7())
	projectID := uuid.Must(uuid.NewV7())
	stateID := uuid.Must(uuid.NewV7())
	now := time.Date(2026, time.December, 29, 12, 0, 0, 0, time.UTC)

	views := map[uuid.UUID]*node.View{
		projectID: {
			ID:        projectID,
			OrgID:     orgID,
			NodeType:  "project",
			Name:      "Tack",
			Props:     map[string]json.RawMessage{"identifier": mustBenchRaw(b, "TACK")},
			CreatedAt: now,
			UpdatedAt: now,
		},
		stateID: {
			ID:        stateID,
			OrgID:     orgID,
			NodeType:  "state",
			Name:      "Todo",
			Props:     map[string]json.RawMessage{"scope_id": mustBenchRaw(b, projectID.String())},
			CreatedAt: now,
			UpdatedAt: now,
		},
	}

	results := make([]node.Summary, 0, 25)

	for i := range 25 {
		id := uuid.Must(uuid.NewV7())
		name := fmt.Sprintf("Benchmark search issue %d", i)
		views[id] = &node.View{
			ID:       id,
			OrgID:    orgID,
			NodeType: "issue",
			Name:     name,
			Props: map[string]json.RawMessage{
				"scope_id": mustBenchRaw(b, projectID.String()),
				"state_id": mustBenchRaw(b, stateID.String()),
				"sequence": mustBenchRaw(b, i+1),
				"priority": mustBenchRaw(b, "high"),
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		results = append(results, node.Summary{ID: id, NodeType: "issue", Name: name})
	}

	reader := &fakeReader{views: views, parents: nil}
	page := service.SearchPage{
		SessionID:   uuid.Must(uuid.NewV7()),
		NextVersion: 1,
		Results:     results,
		Complete:    true,
	}
	ctx := b.Context()

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		loaded, err := searchResultViews(ctx, reader, page.Results)
		if err != nil {
			b.Fatalf("searchResultViews: %v", err)
		}

		rc := newRenderCtxWithTypes(ctx, reader, nil, nil)
		_, renderErr := renderSearchPage(rc, page, loaded, nil)
		if renderErr != nil {
			b.Fatal(renderErr)
		}

	}
}

func mustBenchRaw(b *testing.B, value any) json.RawMessage {
	b.Helper()
	switch v := value.(type) {
	case string:
		return json.RawMessage(fmt.Sprintf("%q", v))
	case int:
		return json.RawMessage(fmt.Sprintf("%d", v))
	default:
		b.Fatalf("unsupported benchmark raw value type %T", value)

		return nil
	}
}
