package search

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ErrRolloutInProgress means the authority already runs another access
// policy transition.
var ErrRolloutInProgress = errors.New("search access rollout is already in progress")

const accessRolloutTargetPrefix = "foundationdb/search/access-rollout/"

// AccessRolloutTargetReference returns the audit target reference for an
// authority's access rollout.
//
// The authority identifier follows the rollout path.
//
//	"foundationdb/search/access-rollout/example"
func AccessRolloutTargetReference(authority string) string {
	return accessRolloutTargetPrefix + authority
}

// ErrNoRolloutInProgress means the authority does not have an access
// policy rollout to roll back.
var ErrNoRolloutInProgress = errors.New("authority does not have a rollout in progress")

// ErrRetirementStarted means retirement has started and the authority
// writes one version. Rollback cannot restore the other version.
var ErrRetirementStarted = errors.New(
	"cannot roll back after retirement of one version has started",
)

// ErrRolloutChanged means another operator changed the rollout after the
// caller read it.
var ErrRolloutChanged = errors.New("rollout changed after the caller read it")

// AccessPhase is the durable step of one authority's access policy rollout.
type AccessPhase string

const (
	// AccessStable writes and queries one active version.
	AccessStable AccessPhase = "stable"
	// AccessBackfill schedules access work that writes the candidate beside
	// the active version on every current page.
	AccessBackfill AccessPhase = "backfill"
	// AccessVerifying reads every current page and requires both versions.
	// After activation it waits until no session reads the previous version.
	AccessVerifying AccessPhase = "verifying"
	// AccessRetiring removes the previous version from every current page.
	AccessRetiring AccessPhase = "retiring"
)

// AccessRollout is the durable access policy state of one permission
// authority. Generation guards rollout checkpoints. PermissionEventVersion
// is the permission event boundary the current verification started from.
type AccessRollout struct {
	AuthorityID                            uuid.UUID
	ActiveVersion, CandidateVersion        string
	PreviousVersion                        string
	WriteVersions                          []string
	Phase                                  AccessPhase
	ScanCursor, VerifyCursor, RetireCursor string
	ScanComplete                           bool
	// AffectedPass reports that the full verification pass has completed and
	// the rollout now verifies nodes in the affected set before activation.
	AffectedPass                       bool
	Generation, PermissionEventVersion int64
	// Initiation identifies the operation that began the current rollout.
	Initiation Initiation //exhaustruct:optional
}

// Activated reports whether the candidate already serves new sessions.
//
// A candidate that has started serving sessions reports success.
//
//	true
func (r AccessRollout) Activated() bool {
	return r.CandidateVersion != "" && r.ActiveVersion == r.CandidateVersion
}

// BeginAccessRollout starts one candidate version for one authority.
// ExpectedGeneration must equal the stored rollout generation.
type BeginAccessRollout struct {
	AuthorityID        uuid.UUID
	CandidateVersion   string
	ExpectedGeneration int64
	// Initiation identifies the operation that requests the rollout.
	Initiation Initiation //exhaustruct:optional
}

// RollbackAccessRollout requests rollback of one authority's access
// policy rollout. ExpectedGeneration must equal the stored rollout
// generation.
type RollbackAccessRollout struct {
	AuthorityID        uuid.UUID
	ExpectedGeneration int64
	// Initiation identifies the operation that requests the rollback.
	Initiation Initiation //exhaustruct:optional
}

// AffectedNodes contains the recording counter and affected set entries for
// the current rollout generation. Recorded counts recordings rather than
// distinct nodes.
type AffectedNodes struct {
	Recorded int64
	Nodes    []uuid.UUID
}

// RolloutDocument is one issued page document a verification step reads.
type RolloutDocument struct {
	NodeID   uuid.UUID
	Document IssuedDocument
}

// DocumentAccess is the stored state and access versions of one page
// document. Found is false when OpenSearch has no document with the ID.
// Generation is the access generation the page stores.
type DocumentAccess struct {
	Found, Retired bool
	Versions       []string
	Generation     int64
}

// RolloutStep is the outcome of one checkpointed rollout step.
type RolloutStep uint8

const (
	// RolloutContinue means the worker releases the claim with no retry
	// delay. The next claim of the rollout runs the next step.
	RolloutContinue RolloutStep = iota + 1
	// RolloutWait means the step waits for pending page work or sessions.
	RolloutWait
	// RolloutComplete means the authority returned to the stable phase.
	RolloutComplete
)

// AccessRolloutStore persists rollouts and checkpoints each bounded step.
type AccessRolloutStore interface {
	Current(ctx context.Context, authorityID uuid.UUID) (AccessRollout, error)
	Begin(ctx context.Context, request BeginAccessRollout) (AccessRollout, error)
	Rollback(ctx context.Context, request RollbackAccessRollout) (AccessRollout, error)
	CompleteScan(ctx context.Context, work Work, rollout AccessRollout, result ScanResult) error
	VerifyDocuments(
		ctx context.Context,
		work Work,
		rollout AccessRollout,
		limit int,
	) ([]RolloutDocument, bool, error)
	CompleteVerify(
		ctx context.Context,
		work Work,
		rollout AccessRollout,
		documents []RolloutDocument,
		states map[string]DocumentAccess,
		done bool,
	) (RolloutStep, error)
	BeginRetire(ctx context.Context, work Work, rollout AccessRollout) error
	Wait(ctx context.Context, work Work) error
}

// AccessStateReader reads the active access version of one authority.
type AccessStateReader interface {
	ActiveAccessVersion(ctx context.Context, authorityID uuid.UUID) (string, error)
}

// AccessVersionSessions reports whether a session still reads an access
// version under one authority.
type AccessVersionSessions interface {
	HasActiveAccessVersion(ctx context.Context, authorityID uuid.UUID, version string) (bool, error)
}

// DocumentAccessReader reads the stored access of exact page documents in
// one physical index.
type DocumentAccessReader interface {
	DocumentAccess(
		ctx context.Context,
		index string,
		documentIDs []string,
	) (map[string]DocumentAccess, error)
}
