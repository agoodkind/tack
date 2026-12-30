package integration_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/org"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
	"goodkind.io/tack/internal/ops"
)

// TestRuntimeAuditSQLAtomicChange checks that ops.IssueAuthToken records one
// format 3 change event. A second ops.IssueAuthToken through a login that
// cannot write audit.pending_events must fail and leave the holder's users,
// api_tokens, and org_members rows and the outbox unchanged. The test uses the
// real relay to verify the ledger change event and checks that removing a
// missing membership returns domain.ErrNotFound without writing an outbox
// event.
func TestRuntimeAuditSQLAtomicChange(t *testing.T) {
	stack := startRuntimeAuditStack(t)
	principal := sqlAuditPrincipal()
	ctx, _ := sqlOperatorContext(t.Context(), principal)
	holder := createSQLAuditUser(t, stack.admin, principal)

	issue, err := ops.IssueAuthToken(
		ctx,
		openTiDBAccounts(t, tidbtest.Engine.TiDB(t)),
		holder.Email,
		sqlAuditTokenLabel,
	)
	if err != nil {
		t.Fatalf("IssueAuthToken error = %v, want nil", err)
	}

	issueEvent := onlyEvent(t, sqlOutboxEvents(t, stack.admin, issue.Token.ID), audit.PhaseChange)
	issued, err := tidb.NewTokenRepo(stack.admin).GetByID(ctx, issue.Token.ID)
	if err != nil {
		t.Fatalf("TokenRepo.GetByID(%s) error = %v, want nil", issue.Token.ID, err)
	}

	holderIDs := []uuid.UUID{holder.ID}
	before := sqlRows(t, stack.admin, holderIDs)
	failedCtx, failedID := sqlOperatorContext(t.Context(), principal)
	_, err = ops.IssueAuthToken(
		failedCtx,
		openTiDBAccounts(t, changeOnlyDSN(t, stack.admin)),
		holder.Email,
		sqlAuditTokenLabel,
	)
	requireAuditWriteFailure(t, "IssueAuthToken", err)
	requireSQLUnchanged(t, stack.admin, holderIDs, before, failedID)

	orgID := uuid.Must(uuid.NewV7())
	removalCtx, removal := sqlAuditContext(t, principal)
	err = tidb.NewOrgMemberRepo(stack.admin).RemoveMember(removalCtx, orgID, holder.ID)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("RemoveMember of a missing membership: err = %v, want domain.ErrNotFound", err)
	}

	if events := sqlOutboxEvents(t, stack.admin, removal.Context.OperationID); len(events) != 0 {
		t.Fatalf("missing membership removal wrote %d outbox events, want 0", len(events))
	}

	startOutboxRelay(t, stack)
	issueRow := requireLedgerChange(t, stack, issueEvent)
	if issueRow.Delta == nil || len(issueRow.Delta.Before) != 0 || len(issueRow.Delta.After) != 0 ||
		issueRow.Delta.BeforeSHA256 != "" ||
		len(issueRow.Delta.AfterSHA256) != sqlAuditRevisionDigestLen {
		t.Fatalf(
			"token creation Delta = %+v, want format 3 creation digest without raw payloads",
			issueRow.Delta,
		)
	}

	requireTokenTarget(t, issueRow, issued.ID)
}

// TestRuntimeAuditMembershipRoleReplacement runs datagen.BootstrapIdentities,
// which creates the first actor and adds its membership with role 20. It sets
// the role to 15 with OrgMemberRepo.AddMember, replaces role 15 with role 20
// via a second datagen.BootstrapIdentities run, repeats role 20, and removes
// the membership. It verifies one format 3 membership change event for each
// addition, replacement, and removal, zero events for the repeated role,
// digest continuity across states, and omission of raw email and display name.
func TestRuntimeAuditMembershipRoleReplacement(t *testing.T) {
	stack := startRuntimeAuditStack(t)
	principal := sqlAuditPrincipal()
	members := tidb.NewOrgMemberRepo(stack.admin)
	dsn := tidbtest.Engine.TiDB(t)
	seed := clock.Now().UnixNano()

	add := newMemberStep(t, principal, sqlAuditAdminRole)
	identities := bootstrapSQLAuditIdentities(t, add.ctx, dsn, seed)
	orgID, holderID := identities.Workspaces[0].OrgID, identities.Workspaces[0].Actors[0].UserID
	demote := newMemberStep(t, principal, sqlAuditMemberRole)
	member := &org.Member{
		ID:        uuid.Nil,
		OrgID:     orgID,
		UserID:    holderID,
		Role:      demote.role,
		CreatedAt: time.Time{},
	}
	if err := members.AddMember(demote.ctx, member); err != nil {
		t.Fatalf("AddMember with role %d: got error %v, want nil", demote.role, err)
	}

	replace := newMemberStep(t, principal, sqlAuditAdminRole)
	bootstrapSQLAuditIdentities(t, replace.ctx, dsn, seed)
	repeat := newMemberStep(t, principal, sqlAuditAdminRole)
	bootstrapSQLAuditIdentities(t, repeat.ctx, dsn, seed)
	membership := requireMembership(t, members, orgID, holderID)
	removeCtx, remove := sqlAuditContext(t, principal)
	if err := members.RemoveMember(removeCtx, orgID, holderID); err != nil {
		t.Fatalf("RemoveMember error = %v, want nil", err)
	}

	requireNoMembership(t, members, orgID, holderID)

	addEvent := onlyEvent(
		t,
		memberEvents(t, stack.admin, add.operation, holderID),
		audit.PhaseChange,
	)
	replaceEvent := onlyEvent(
		t,
		memberEvents(t, stack.admin, replace.operation, holderID),
		audit.PhaseChange,
	)
	removeEvent := onlyEvent(t, memberEvents(t, stack.admin, remove, holderID), audit.PhaseChange)
	userEvent := onlyEvent(t, sqlOutboxEvents(t, stack.admin, holderID), audit.PhaseChange)
	if repeatEvents := memberEvents(t, stack.admin, repeat.operation, holderID); len(
		repeatEvents,
	) != 0 {
		t.Fatalf("membership events for an unchanged role = %d, want 0", len(repeatEvents))
	}

	holder, err := tidb.NewUserRepo(stack.admin).GetByID(t.Context(), holderID)
	if err != nil {
		t.Fatalf("UserRepo.GetByID(%s) error = %v, want nil", holderID, err)
	}

	startOutboxRelay(t, stack)

	requireUserChange(t, stack, userEvent, holder)
	want := memberRecord{
		ID:        membership.ID,
		OrgID:     orgID,
		UserID:    holderID,
		Role:      sqlAuditAdminRole,
		CreatedAt: membership.CreatedAt,
	}
	addRow := requireLedgerChange(t, stack, addEvent)
	requireMemberTarget(t, addRow, want)
	if addRow.Delta == nil || addRow.Delta.BeforeSHA256 != "" ||
		len(addRow.Delta.AfterSHA256) != sqlAuditRevisionDigestLen {
		t.Fatalf("addition Delta = %+v, want creation digest", addRow.Delta)
	}

	replaceRow := requireLedgerChange(t, stack, replaceEvent)
	requireMemberTarget(t, replaceRow, want)
	if replaceRow.Action != string(audit.VerbOrgMemberRoleSet) || replaceRow.Delta == nil ||
		len(replaceRow.Delta.BeforeSHA256) != sqlAuditRevisionDigestLen ||
		len(replaceRow.Delta.AfterSHA256) != sqlAuditRevisionDigestLen ||
		replaceRow.Delta.BeforeSHA256 == replaceRow.Delta.AfterSHA256 {
		t.Fatalf(
			"replacement Action = %s, Delta = %+v; want %s with distinct before/after digests",
			replaceRow.Action,
			replaceRow.Delta,
			audit.VerbOrgMemberRoleSet,
		)
	}

	removeRow := requireLedgerChange(t, stack, removeEvent)
	requireMemberTarget(t, removeRow, want)
	if removeRow.Delta == nil || removeRow.Delta.AfterSHA256 != "" ||
		removeRow.Delta.BeforeSHA256 != replaceRow.Delta.AfterSHA256 {
		t.Fatalf(
			"removal Delta = %+v, want BeforeSHA256 = %s and empty AfterSHA256",
			removeRow.Delta,
			replaceRow.Delta.AfterSHA256,
		)
	}
}

// TestRuntimeAuditTokenMetadata issues, validates, and revokes a token using
// ctx with an operator principal and command operation ID. It requires
// validation to leave last_used nil without adding an outbox event. It checks
// both change events omit the raw token and its SHA-256 hash, use the command
// ID as OperationID, identify the principal as the actor, and record matching
// format 3 revision digests.
func TestRuntimeAuditTokenMetadata(t *testing.T) {
	stack := startRuntimeAuditStack(t)
	principal := sqlAuditPrincipal()
	ctx, commandID := sqlOperatorContext(t.Context(), principal)
	holder := createSQLAuditUser(t, stack.admin, principal)
	tokens := tidb.NewTokenRepo(stack.admin)

	issue, err := ops.IssueAuthToken(
		ctx,
		openTiDBAccounts(t, tidbtest.Engine.TiDB(t)),
		holder.Email,
		sqlAuditTokenLabel,
	)
	if err != nil {
		t.Fatalf("IssueAuthToken error = %v, want nil", err)
	}

	issueEvent := onlyEvent(t, sqlOutboxEvents(t, stack.admin, issue.Token.ID), audit.PhaseChange)
	if _, err := tokens.Validate(ctx, issue.Raw); err != nil {
		t.Fatalf("Validate error = %v, want nil", err)
	}

	tokenRow, err := tokens.GetByID(ctx, issue.Token.ID)
	if err != nil || tokenRow.LastUsed != nil {
		t.Fatalf("token after Validate = %+v, %v; want nil LastUsed and nil error", tokenRow, err)
	}

	onlyEvent(t, sqlOutboxEvents(t, stack.admin, issue.Token.ID), audit.PhaseChange)
	if _, err := ops.RevokeAuthToken(
		ctx,
		openTiDBAccounts(t, tidbtest.Engine.TiDB(t)),
		issue.Token.ID,
	); err != nil {
		t.Fatalf("RevokeAuthToken error = %v, want nil", err)
	}

	tokenEvents := sqlOutboxEvents(t, stack.admin, issue.Token.ID)
	if len(tokenEvents) != 2 {
		t.Fatalf("token events = %d, want 2", len(tokenEvents))
	}

	startOutboxRelay(t, stack)

	digest := sha256.Sum256([]byte(issue.Raw))
	secrets := []string{issue.Raw, hex.EncodeToString(digest[:])}
	issueRow := requireLedgerChange(t, stack, issueEvent)

	revokeRow := requireLedgerChange(t, stack, tokenEvents[1])
	for _, row := range []audit.Row{issueRow, revokeRow} {
		requireTokenTarget(t, row, issue.Token.ID)
		requireNoSecrets(t, row, secrets)
		if row.Context.OperationID != commandID || row.ActorID != principal.ID {
			t.Fatalf(
				"event %s OperationID = %s, ActorID = %s; want commandID = %s and principal.ID = %s",
				row.EventID,
				row.Context.OperationID,
				row.ActorID,
				commandID,
				principal.ID,
			)
		}
	}

	if issueRow.Delta == nil || issueRow.Delta.BeforeSHA256 != "" ||
		len(issueRow.Delta.AfterSHA256) != sqlAuditRevisionDigestLen {
		t.Fatalf("issue Delta = %+v, want creation digest", issueRow.Delta)
	}

	if revokeRow.Delta == nil || revokeRow.Delta.AfterSHA256 != "" ||
		revokeRow.Delta.BeforeSHA256 != issueRow.Delta.AfterSHA256 ||
		revokeRow.Action != string(audit.VerbAuthTokenRevoke) {
		t.Fatalf(
			"revocation row Action = %s, Delta = %+v; want %s with BeforeSHA256 = %s and empty AfterSHA256",
			revokeRow.Action,
			revokeRow.Delta,
			audit.VerbAuthTokenRevoke,
			issueRow.Delta.AfterSHA256,
		)
	}
}
