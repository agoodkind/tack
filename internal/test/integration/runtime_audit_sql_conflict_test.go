package integration_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/domain/org"
)

const (
	// conflictBlockerRole is the role that the conflicting transaction stores.
	conflictBlockerRole = 15
	// conflictMemberRole is the role that AddMember stores.
	conflictMemberRole = 20
	// conflictWaitDeadline limits the wait for AddMember to block on the
	// conflicting transaction.
	conflictWaitDeadline = 30 * time.Second
	// conflictPollInterval is the pause between checks of information_schema.processlist.
	conflictPollInterval = 50 * time.Millisecond
)

// TestRuntimeAuditSQLMembershipConflictRetry verifies that AddMember blocks on
// an uncommitted conflicting membership insert, updates the role to
// conflictMemberRole after the blocker commits, and records one
// org.member_role_set change event.
func TestRuntimeAuditSQLMembershipConflictRetry(t *testing.T) {
	admin := ledgerAdminPool(t)
	principal := sqlAuditPrincipal()
	holder := createSQLAuditUser(t, admin, principal)
	orgID := uuid.Must(uuid.NewV7())

	blocker, err := admin.BeginTx(
		t.Context(),
		&sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: false},
	)
	if err != nil {
		t.Fatalf("begin the conflicting transaction: got error %v, want nil", err)
	}

	t.Cleanup(func() { _ = blocker.Rollback() })
	blockerID := uuid.Must(uuid.NewV7())
	if _, err := blocker.ExecContext(
		t.Context(),
		"INSERT INTO tack.org_members (id, org_id, user_id, role) VALUES (?, ?, ?, ?)",
		blockerID[:],
		orgID[:],
		holder.ID[:],
		conflictBlockerRole,
	); err != nil {
		t.Fatalf("insert the conflicting membership: got error %v, want nil", err)
	}

	ctx, operation := sqlAuditContext(t, principal)
	member := &org.Member{
		ID:        uuid.Nil,
		OrgID:     orgID,
		UserID:    holder.ID,
		Role:      conflictMemberRole,
		CreatedAt: time.Time{},
	}
	added := make(chan error, 1)
	go func() { added <- tidb.NewOrgMemberRepo(admin).AddMember(ctx, member) }()
	waitForBlockedMemberInsert(t, admin, added)
	if err := blocker.Commit(); err != nil {
		t.Fatalf("commit the conflicting transaction: got error %v, want nil", err)
	}

	if err := <-added; err != nil {
		t.Fatalf("AddMember after a conflicting commit: got error %v, want nil", err)
	}

	stored := requireMemberRole(t, admin, orgID, holder.ID)
	if stored.Role != conflictMemberRole || stored.ID != member.ID {
		t.Fatalf(
			"stored membership = %+v, want role %d and ID %s",
			stored,
			conflictMemberRole,
			member.ID,
		)
	}

	changes, failures := 0, 0

	for _, event := range sqlOutboxEvents(t, admin, operation.Context.OperationID) {
		switch event.Context.Phase {
		case audit.PhaseChange:
			changes++
			if event.Verb != string(audit.VerbOrgMemberRoleSet) {
				t.Fatalf("change event verb = %s, want %s", event.Verb, audit.VerbOrgMemberRoleSet)
			}
		case audit.PhaseResult:
			failures++
		case audit.PhaseIntent, audit.PhaseRead:
		}
	}

	if changes != 1 || failures != 0 {
		t.Fatalf(
			"outbox events for operation %s = %d changes and %d results, want 1 change and 0 results",
			operation.Context.OperationID,
			changes,
			failures,
		)
	}
}

// waitForBlockedMemberInsert waits until another session is actively running
// the membership query or insert of AddMember. It fails the test when
// AddMember returns first or the deadline passes.
func waitForBlockedMemberInsert(t *testing.T, pool *sql.DB, added <-chan error) {
	t.Helper()
	const query = `
		SELECT COUNT(*)
		  FROM information_schema.processlist
		 WHERE id <> CONNECTION_ID()
		   AND info LIKE '%tack.org_members%'`

	deadline := clock.Now().Add(conflictWaitDeadline)
	for clock.Now().Before(deadline) {
		select {
		case err := <-added:
			t.Fatalf("AddMember returned before the conflicting transaction committed: %v", err)
		default:
		}

		var waiting int
		if err := pool.QueryRowContext(t.Context(), query).Scan(&waiting); err != nil {
			t.Fatalf("read information_schema.processlist: got error %v, want nil", err)
		}

		if waiting > 0 {
			return
		}

		time.Sleep(conflictPollInterval)
	}

	t.Fatalf(
		"AddMember did not block on the conflicting transaction within %s",
		conflictWaitDeadline,
	)
}

// requireMemberRole returns the membership for userID in orgID.
// It fails the test if ListMembers fails or the match count is not 1.
func requireMemberRole(t *testing.T, pool *sql.DB, orgID, userID uuid.UUID) *org.Member {
	t.Helper()
	listed, err := tidb.NewOrgMemberRepo(pool).ListMembers(t.Context(), orgID)
	if err != nil {
		t.Fatalf("ListMembers(%s): got error %v, want nil", orgID, err)
	}

	var found []*org.Member

	for _, stored := range listed {
		if stored.UserID == userID {
			found = append(found, stored)
		}
	}

	if len(found) != 1 {
		t.Fatalf(
			"ListMembers(%s) has %d memberships for user %s, want 1",
			orgID,
			len(found),
			userID,
		)
	}

	return found[0]
}
