package datagen

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
)

func (m *searchMixed) editIssue(callContext context.Context, index int, node *searchMixedNode) {
	revision := node.revision + 1
	marker := newSearchMixedMarker()
	tenant := m.tenants[node.tenant]
	_, err := m.driver(index).Call(
		callContext,
		tenant.token(),
		"tack_update_issue",
		m.issueArguments(tenant, node.id.String(), "", marker),
	)
	if err != nil {
		m.writeFailed(callContext, "qa.datagen.search_mixed_edit_failed", err)
		m.forgetAbsent(callContext, node)
		return
	}
	committed, err := m.committedAt(callContext, node.id)
	if err != nil {
		m.writeFailed(callContext, "qa.datagen.search_mixed_edit_time_unread", err)
		return
	}
	m.nodeMutex.Lock()
	node.revision, node.marker, node.settled = revision, marker, false
	m.nodeMutex.Unlock()
	m.stats.count(&m.stats.edits)
	m.trackMarker(node, marker, committed)
}

func (m *searchMixed) deleteIssue(callContext context.Context, index int, node *searchMixedNode) {
	if err := m.deleteNode(callContext, index, node.tenant, node.id); err != nil {
		m.writeFailed(callContext, "qa.datagen.search_mixed_delete_failed", err)
		m.forgetAbsent(callContext, node)
		return
	}
	m.recordDeleted(node)
}

func (m *searchMixed) recordDeleted(node *searchMixedNode) {
	m.nodeMutex.Lock()
	m.nodes = slices.DeleteFunc(
		m.nodes,
		func(candidate *searchMixedNode) bool { return candidate == node },
	)
	marker := node.marker
	m.nodeMutex.Unlock()
	m.stats.count(&m.stats.deletes)
	m.trackDeletion(node, marker)
}

// forgetAbsent checks for a committed deletion after a failed write.
func (m *searchMixed) forgetAbsent(ctx context.Context, node *searchMixedNode) {
	view, err := m.stores.Views.Get(ctx, node.id)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"qa.datagen.search_mixed_node_unread",
			slog.String("node_id", node.id.String()),
			slog.String("err", err.Error()),
		)
		return
	}
	if view == nil {
		m.recordDeleted(node)
	}
}

// deleteNode deletes one issue of one tenant through a public call and records its ID.
func (m *searchMixed) deleteNode(ctx context.Context, index, tenant int, nodeID uuid.UUID) error {
	owner := m.tenants[tenant]
	_, err := m.driver(index).Call(
		ctx,
		owner.token(),
		"tack_delete_issue",
		ToolArguments{
			WorkspaceReference: owner.entry(),
			ProjectReference:   "",
			IssueReference:     "",
			Name:               "",
			Properties:         nil,
			NodeID:             nodeID.String(),
			Query:              "",
			NodeType:           "",
			Direction:          "",
			SourceID:           "",
			RelationType:       "",
			TargetID:           "",
		},
	)
	if err != nil {
		return err
	}
	m.nodeMutex.Lock()
	if m.deleted == nil {
		m.deleted = make(map[uuid.UUID]time.Time)
	}
	m.deleted[nodeID] = clock.Now()
	m.nodeMutex.Unlock()
	return nil
}

// deletedBefore reports whether a public delete of nodeID returned before moment.
func (m *searchMixed) deletedBefore(nodeID uuid.UUID, moment time.Time) bool {
	m.nodeMutex.Lock()
	defer m.nodeMutex.Unlock()
	deletedAt, deleted := m.deleted[nodeID]
	return deleted && deletedAt.Before(moment)
}
