package search

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ErrRebuildInProgress means another index replacement already runs or its
// old index still waits for retirement.
var ErrRebuildInProgress = errors.New("an index replacement is already in progress")

// ErrIndexNotFound means the physical index of an index operation does not
// exist.
var ErrIndexNotFound = errors.New("the search index does not exist")

// ErrIndexNotReady means an index health wait ended before the index health
// was green.
var ErrIndexNotReady = errors.New("the search index is not green")

// ReplacementMode selects how the replacement index receives its documents.
type ReplacementMode string

const (
	// ReplacementFull builds an empty index from FoundationDB pages.
	ReplacementFull ReplacementMode = "full"
	// ReplacementSplit splits the serving index into more primary shards and
	// keeps every stored embedding.
	ReplacementSplit ReplacementMode = "split"
)

// RebuildState is the durable step of the one index replacement.
type RebuildState string

const (
	// RebuildCreating creates the empty target, or pauses claims, blocks
	// source writes, and splits the source.
	RebuildCreating RebuildState = "creating"
	// RebuildCopying schedules one copy item for every FoundationDB node.
	RebuildCopying RebuildState = "copying"
	// RebuildVerifying reads every current page from the target.
	RebuildVerifying RebuildState = "verifying"
	// RebuildSwitching pauses claims and switches the public alias.
	RebuildSwitching RebuildState = "switching"
	// RebuildRetiring deletes the old index after its sessions end.
	RebuildRetiring RebuildState = "retiring"
	// RebuildFailed restores source writes and deletes the failed target.
	RebuildFailed RebuildState = "failed"
)

// Rebuild is the durable state of the one index replacement. From the
// copying state through the switch, every search write also writes the
// target. The switch replays no journal.
type Rebuild struct {
	ID                                     uuid.UUID
	Mode                                   ReplacementMode
	State                                  RebuildState
	SourceIndex, TargetIndex               string
	ScanCursor, VerifyCursor, Failure      string
	PrimaryShards, RoutingShards, Replicas int
	ScanComplete, Paused, Restored         bool
	PausedAt                               time.Time
	Generation                             int64
	// Initiation identifies the operation that began the replacement.
	Initiation Initiation //exhaustruct:optional
}

// Mirror returns the replacement index in the copying, verifying, and
// switching states.
//
// Every search write in those states also writes that index. Mirror returns
// an empty string in every other state.
//
//	"replacement-2"
func (r Rebuild) Mirror() string {
	switch r.State {
	case RebuildCopying, RebuildVerifying, RebuildSwitching:
		return r.TargetIndex
	case RebuildCreating, RebuildRetiring, RebuildFailed:
	}

	return ""
}

// BeginRebuild requests one replacement with its target topology.
type BeginRebuild struct {
	Mode                                   ReplacementMode
	PrimaryShards, RoutingShards, Replicas int
	Restored                               bool
	Reason                                 string
	// Initiation identifies the operation that requests the replacement.
	Initiation Initiation //exhaustruct:optional
}

// Validate rejects a mode other than full or split, an invalid shard
// topology, and a restored split.
//
// The request must specify a supported mode.
//
//	"full"
func (r BeginRebuild) Validate() error {
	if r.Mode != ReplacementFull && r.Mode != ReplacementSplit {
		return validationError(fmt.Sprintf("replacement mode %q is not full or split", r.Mode))
	}

	if r.PrimaryShards < 1 || r.RoutingShards < r.PrimaryShards || r.Replicas < 0 {
		return validationError(
			fmt.Sprintf(
				"replacement topology %d/%d/%d is invalid",
				r.PrimaryShards,
				r.RoutingShards,
				r.Replicas,
			),
		)
	}

	if r.RoutingShards%r.PrimaryShards != 0 {
		return validationError(
			fmt.Sprintf(
				"replacement routing shards %d must be divisible by primaries %d",
				r.RoutingShards,
				r.PrimaryShards,
			),
		)
	}

	if r.Restored && r.Mode != ReplacementFull {
		return errARestoredReplacementMustRebuildFromFoundationDB
	}

	return nil
}
