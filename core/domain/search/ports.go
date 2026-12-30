package search

import (
	"context"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// ContentReader returns bounded pages and scans the nodes of one
// organization.
type ContentReader interface {
	Content(ctx context.Context, request ContentRequest) (node.ContentPage, error)
	ScanSearch(ctx context.Context, orgID uuid.UUID, cursor string, limit int) (ScanResult, error)
}

// AccessReader compiles current access for a node. Its Dependents method
// reads one bounded page of the nodes that derive their access from that
// node under the recorded policy versions. For a deleted node, Dependents
// reads one bounded page of the node's recorded counterparts.
type AccessReader interface {
	Compile(ctx context.Context, work Work) (node.SearchAccess, error)
	Dependents(ctx context.Context, work Work, limit int) (node.IDPage, error)
}

// WorkLeases claims, yields, and releases durable work. Claim returns false
// and a nil error when the requested class does not have a claimable item.
// Release records a failure, keeps the work pending, and delays the next
// claim. Exclude retires the node's pages, records the exclusion, and
// clears the work.
type WorkLeases interface {
	Claim(
		ctx context.Context,
		class WorkClass,
		owner string,
		lease time.Duration,
	) (Work, bool, error)
	Yield(ctx context.Context, work Work) error
	Release(ctx context.Context, work Work, failure Failure) error
	Exclude(ctx context.Context, work Work, reason string) error
}

// ContentCheckpoints registers and checkpoints content pages.
type ContentCheckpoints interface {
	Register(ctx context.Context, work Work, page node.ContentPage) (WriteIntent, error)
	CompletePage(ctx context.Context, intent WriteIntent, cursor string, done bool) error
	RecordMirrorMiss(ctx context.Context, intent WriteIntent) error
	CompleteRefresh(ctx context.Context, work Work) error
	Restart(ctx context.Context, work Work) error
}

// BatchCheckpoints reads issued documents and checkpoints bounded batches.
// BeginAccess records compiled access before the worker sends any page
// update.
type BatchCheckpoints interface {
	Documents(ctx context.Context, work Work, limit int) (DocumentBatch, error)
	CompleteRetirement(ctx context.Context, work Work, accepted []IssuedDocument, done bool) error
	BeginAccess(ctx context.Context, work Work, access node.SearchAccess) (AccessPlan, error)
	CompleteAccess(ctx context.Context, work Work, checkpoint AccessCheckpoint) error
	ScheduleDependents(ctx context.Context, work Work, page node.IDPage) error
	IndexMetadata(ctx context.Context, work Work) error
	CompleteRescan(ctx context.Context, work Work, result ScanResult) error
}

// WorkStore owns durable claims and checkpoints in FoundationDB.
type WorkStore interface {
	WorkLeases
	ContentCheckpoints
	BatchCheckpoints
}

// PageWriter writes, updates, or retires page documents in OpenSearch.
// Batch writes return the length of the accepted contiguous prefix.
type PageWriter interface {
	Put(ctx context.Context, intent WriteIntent) (int, error)
	UpdateAccess(ctx context.Context, intent AccessIntent) (int, error)
	Retire(ctx context.Context, intent RetirementIntent) (int, error)
	Refresh(ctx context.Context, index string) error
}
