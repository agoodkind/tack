// act_as.go records an operator grant before writing product data as a user
// (TACK-424). The product ledger row records the user as actor and includes
// the operator and grant ID under the row hash. Grant recording must succeed
// before the product write.

package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/domain/user"
	"goodkind.io/tack/core/service"
	"goodkind.io/tack/internal/clispec"
)

var errActAsReasonRequired = errors.New(
	"a reason is required for the grant record and the user's ledger row",
)

const (
	// actAsTool distinguishes operator act-as writes from MCP calls in
	// user rows.
	actAsTool = "ops_act_as_create"
	// actAsRecordTimeout limits grant recording independently of command
	// cancellation.
	actAsRecordTimeout = 30 * time.Second
)

type actAsUserFinder interface {
	GetByEmail(ctx context.Context, email string) (*user.User, error)
}

type actAsOrgLister interface {
	ListOrgIDsForUser(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

type actAsNodeCreator interface {
	Create(ctx context.Context, in service.CreateInput) (*service.CreateResult, error)
}

type actAsNodeResolver interface {
	Resolve(ctx context.Context, nodeID uuid.UUID) (*node.Resolve, error)
}

// actAsDeps provides dependencies independently of the CLI factory.
type actAsDeps struct {
	outbox   audit.OutboxWriter
	identity audit.OperatorIdentitySource
	users    actAsUserFinder
	members  actAsOrgLister
	reader   actAsNodeResolver
	nodes    actAsNodeCreator
}

// actAsGrantExtra records the target user, organization, parent, and reason.
// The product row records the same grant ID. Service principals also record
// the agent session and accountable operator in SessionID and OnBehalfOf.
type actAsGrantExtra struct {
	GrantID      uuid.UUID            `json:"grant_id"`
	TargetUserID uuid.UUID            `json:"target_user_id"`
	TargetEmail  string               `json:"target_email"`
	OrgID        uuid.UUID            `json:"org_id"`
	Reason       string               `json:"reason"`
	NodeType     string               `json:"node_type"`
	ParentID     uuid.UUID            `json:"parent_id"`
	SessionID    string               `json:"session_id,omitempty"`
	OnBehalfOf   *audit.ActProvenance `json:"on_behalf_of,omitempty"`
}

// actAsCreateResult reports what the command did or would do.
type actAsCreateResult struct {
	clispec.ResultMarker

	Command      string `json:"command"`
	DryRun       bool   `json:"dry_run"`
	UserID       string `json:"user_id"`
	Email        string `json:"email"`
	OrgID        string `json:"org_id"`
	ParentID     string `json:"parent_id"`
	NodeType     string `json:"node_type"`
	GrantID      string `json:"grant_id,omitempty"`
	NodeID       string `json:"node_id,omitempty"`
	RowCommitted bool   `json:"row_committed"`
}

// actAsTarget records the resolved user, organization, and parent for a write.
type actAsTarget struct {
	user     *user.User
	orgID    uuid.UUID
	parentID uuid.UUID
}

func runActAsCreate(
	ctx context.Context,
	deps actAsDeps,
	input actAsCreateInput,
	sink clispec.ResultSink,
	execute bool,
) error {
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		return errActAsReasonRequired
	}

	if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.NodeType) == "" {
		return errNodeTypeAndNameAreRequired
	}

	target, err := resolveActAsTarget(ctx, deps, input)
	if err != nil {
		return err
	}

	result := actAsCreateResult{
		ResultMarker: clispec.ResultMarker{},
		Command:      "ops.act_as.create",
		DryRun:       !execute,
		UserID:       target.user.ID.String(),
		Email:        target.user.Email,
		OrgID:        target.orgID.String(),
		ParentID:     target.parentID.String(),
		NodeType:     input.NodeType,
		GrantID:      "",
		NodeID:       "",
		RowCommitted: false,
	}
	if !execute {
		return writeActAsResult(ctx, sink, result)
	}

	principal, err := deps.identity.Resolve(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "act_as.principal_failed", slog.String("err", err.Error()))

		return fmt.Errorf("resolve the operator for the act-as grant: %w", err)
	}

	if err := requireAccountableOperator(ctx, principal); err != nil {
		return err
	}

	grantID, err := uuid.NewV7()
	if err != nil {
		slog.ErrorContext(ctx, "act_as.grant_id_failed", slog.String("err", err.Error()))

		return fmt.Errorf("generate the act-as grant id: %w", err)
	}

	grant := actAsGrantExtra{
		GrantID:      grantID,
		TargetUserID: target.user.ID,
		TargetEmail:  target.user.Email,
		OrgID:        target.orgID,
		Reason:       reason,
		NodeType:     input.NodeType,
		ParentID:     target.parentID,
		SessionID:    principal.SessionID,
		OnBehalfOf:   onBehalfOfWithReason(principal, reason),
	}
	if err := recordActAsGrant(ctx, deps.outbox, principal, grant); err != nil {
		return err
	}

	result.GrantID = grant.GrantID.String()
	created, err := createAsUser(
		ctx,
		deps.nodes,
		target,
		input,
		userRowProvenance(principal, grant.GrantID, reason),
	)
	if err != nil {
		return err
	}

	result.NodeID = created.nodeID.String()
	result.RowCommitted = created.rowCommitted

	return writeActAsResult(ctx, sink, result)
}
