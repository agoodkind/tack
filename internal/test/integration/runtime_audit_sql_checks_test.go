package integration_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/domain/org"
	"goodkind.io/tack/internal/domain/user"
)

const (
	sqlAuditMemberRole        = 15
	sqlAuditAdminRole         = 20
	sqlAuditTokenLabel        = "runtime audit"
	sqlAuditRevisionDigestLen = 64
	sqlAuditResourceURIPrefix = "tack:resource/"
)

// memberStep pairs a membership role with its mutation context and operation.
type memberStep struct {
	ctx       context.Context
	operation audit.Event
	role      int
}

// newMemberStep creates a mutation context and operation for principal and
// returns them with role as a membership test step.
func newMemberStep(t *testing.T, principal audit.OperatorPrincipal, role int) memberStep {
	t.Helper()
	ctx, operation := sqlAuditContext(t, principal)

	return memberStep{ctx: ctx, operation: operation, role: role}
}

type memberRecord struct {
	ID        uuid.UUID `json:"id"`
	OrgID     uuid.UUID `json:"org_id"`
	UserID    uuid.UUID `json:"user_id"`
	Role      int       `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// requireUserChange waits for the user creation ledger row and checks that it
// records a format 3 creation digest without exposing the raw email or display
// name.
func requireUserChange(
	t *testing.T,
	stack runtimeAuditStack,
	sent audit.Event,
	holder *user.User,
) {
	t.Helper()
	row := requireLedgerChange(t, stack, sent)
	if row.Delta == nil || len(row.Delta.Before) != 0 || len(row.Delta.After) != 0 ||
		row.Delta.BeforeSHA256 != "" || len(row.Delta.AfterSHA256) != sqlAuditRevisionDigestLen {
		t.Fatalf("row.Delta = %+v, want format 3 creation digest without raw payloads", row.Delta)
	}

	requireNoSecrets(t, row, []string{holder.Email, holder.DisplayName})
}

// requireMembership returns the stored membership of userID in orgID and
// requires its role to equal sqlAuditAdminRole.
func requireMembership(
	t *testing.T,
	members *tidb.OrgMemberRepo,
	orgID uuid.UUID,
	userID uuid.UUID,
) *org.Member {
	t.Helper()
	listed, err := members.ListMembers(t.Context(), orgID)
	if err != nil {
		t.Fatalf("ListMembers(%s) error = %v, want nil", orgID, err)
	}

	for _, member := range listed {
		if member.UserID == userID && member.Role == sqlAuditAdminRole {
			return member
		}
	}

	t.Fatalf(
		"ListMembers(%s) = %+v; want a member for user %s with Role sqlAuditAdminRole",
		orgID,
		listed,
		userID,
	)

	return nil
}

// requireNoMembership requires orgID to list no membership for userID.
func requireNoMembership(t *testing.T, members *tidb.OrgMemberRepo, orgID, userID uuid.UUID) {
	t.Helper()
	listed, err := members.ListMembers(t.Context(), orgID)
	if err != nil {
		t.Fatalf("ListMembers(%s) error = %v, want nil", orgID, err)
	}

	for _, member := range listed {
		if member.UserID == userID {
			t.Fatalf(
				"ListMembers(%s) lists user %s after RemoveMember, want no membership",
				orgID,
				userID,
			)
		}
	}
}

// memberEvents returns the change events of operation in the operator outbox
// that target a membership of userID.
func memberEvents(
	t *testing.T,
	pool *sql.DB,
	operation audit.Event,
	userID uuid.UUID,
) []audit.Event {
	t.Helper()
	matched := make([]audit.Event, 0)

	for _, event := range sqlOutboxEvents(t, pool, operation.Context.OperationID) {
		target := event.Context.Target
		if target != nil && target.Kind == audit.TargetKindRelationship &&
			target.TargetID == userID {
			matched = append(matched, event)
		}
	}

	return matched
}

func requireMemberTarget(t *testing.T, row audit.Row, want memberRecord) {
	t.Helper()
	target := row.Context.Target
	if target == nil || target.Kind != audit.TargetKindRelationship || target.ID != want.ID ||
		target.SourceID != want.OrgID || target.TargetID != want.UserID {
		t.Fatalf(
			"membership target = %+v, want audit.TargetKindRelationship with ID %s, TargetID %s, and SourceID %s",
			target,
			want.ID,
			want.UserID,
			want.OrgID,
		)
	}
}

func requireTokenTarget(t *testing.T, row audit.Row, tokenID uuid.UUID) {
	t.Helper()
	target := row.Context.Target
	if target == nil || target.Kind != audit.TargetKindResource || target.ID != tokenID ||
		target.URI != sqlAuditResourceURIPrefix+tokenID.String() {
		t.Fatalf(
			"token target = %+v, want audit.TargetKindResource with ID %s and URI %s%s",
			target,
			tokenID,
			sqlAuditResourceURIPrefix,
			tokenID,
		)
	}
}

func requireNoSecrets(t *testing.T, row audit.Row, secrets []string) {
	t.Helper()
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatalf("encode ledger row %s: got error %v, want nil", row.EventID, err)
	}

	for _, secret := range secrets {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf(
				"ledger row %s contains a value from secrets; the test requires the row to omit every value in secrets",
				row.EventID,
			)
		}
	}
}
