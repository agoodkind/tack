package search

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// RebuildDocument is one current page the verification step reads from the
// target, with the write versions its authority requires.
type RebuildDocument struct {
	OrgID, NodeID uuid.UUID
	Document      IssuedDocument
	Versions      []string
}

// RebuildBatch is one bounded verification read. NextCursor marks the
// position after the last issued document the read examined. The read
// examines documents of older revisions that cleanup still retires.
type RebuildBatch struct {
	Documents  []RebuildDocument
	NextCursor string
	Done       bool
}

// RebuildLifecycle begins, advances, switches, and finishes the replacement.
type RebuildLifecycle interface {
	CurrentRebuild(ctx context.Context) (Rebuild, bool, error)
	BeginRebuild(ctx context.Context, request BeginRebuild) (Rebuild, error)
	AdvanceRebuild(ctx context.Context, work Work, current Rebuild, next Rebuild) error
	CompleteSwitch(ctx context.Context, work Work, rebuild Rebuild) error
	FinishRebuild(ctx context.Context, work Work, rebuild Rebuild) error
	WaitRebuild(ctx context.Context, work Work) error
}

// RebuildProgress schedules copies, verifies the target, and retires the
// sessions of the old index in bounded steps.
type RebuildProgress interface {
	CopyNextNodes(ctx context.Context, work Work, rebuild Rebuild) error
	CopiesPending(ctx context.Context) (bool, error)
	VerifyRebuildDocuments(
		ctx context.Context,
		work Work,
		rebuild Rebuild,
		limit int,
	) (RebuildBatch, error)
	CompleteRebuildVerify(
		ctx context.Context,
		work Work,
		rebuild Rebuild,
		batch RebuildBatch,
		states map[string]DocumentAccess,
	) (bool, error)
	RetireIndexSessions(ctx context.Context, index string, limit int) (bool, error)
}

// RebuildStore persists the replacement in FoundationDB.
type RebuildStore interface {
	RebuildLifecycle
	RebuildProgress
}

// IndexReplacer performs the physical index operations of a replacement
// through the official client. SetWriteBlock returns [ErrIndexNotFound]
// when the index does not exist. WaitGreen waits at most the given duration
// and returns [ErrIndexNotReady] when the index is not green by then.
type IndexReplacer interface {
	CreateReplacement(
		ctx context.Context,
		index string,
		primaries int,
		routing int,
		replicas int,
	) error
	SplitIndex(ctx context.Context, source string, target string, primaries int, replicas int) error
	SetWriteBlock(ctx context.Context, index string, blocked bool) error
	PublicAliasTarget(ctx context.Context) (string, error)
	SwitchPublicAlias(ctx context.Context, from string, to string) error
	WaitGreen(ctx context.Context, index string, timeout time.Duration) error
	DeleteIndex(ctx context.Context, index string) error
}

// RetentionStats reports the retired pages and primary bytes of one index.
type RetentionStats struct {
	RetiredPages, PrimaryBytes int64
}

// RetentionReader reads the retention statistics of one physical index.
type RetentionReader interface {
	IndexRetention(ctx context.Context, index string) (RetentionStats, error)
}
