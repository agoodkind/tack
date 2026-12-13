package tidb

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/org"
)

// OrgMemberRepo reads and changes organization membership in TiDB.
type OrgMemberRepo struct {
	db *sql.DB
}

// NewOrgMemberRepo creates a TiDB membership repository.
//
// The caller owns and closes the supplied pool.
//
// Example:
//
//	defer database.Close()
//	members := NewOrgMemberRepo(database)
//	if err := members.AddMember(ctx, member); err != nil {
//		return err
//	}
func NewOrgMemberRepo(db *sql.DB) *OrgMemberRepo {
	return &OrgMemberRepo{db: db}
}

const memberColumns = "id, org_id, user_id, role, created_at"

// AddMember creates a membership or changes its role.
//
// The write commits with its audit event. An unchanged role skips the write.
//
// For an existing member with role 15:
//   - Requesting role 20 updates the membership and queues org.member_role_set.
//   - Requesting role 15 does not write a membership change or audit event.
func (repo *OrgMemberRepo) AddMember(ctx context.Context, member *org.Member) error {
	operation, err := accountOperation(ctx, audit.VerbOrgMemberAdd, member.OrgID)
	if err != nil {
		return err
	}

	var stored *org.Member
	err = changeTransaction(
		ctx,
		repo.db,
		func(transaction *sql.Tx) error {
			previous, err := lockMember(ctx, transaction, member.OrgID, member.UserID)
			if err != nil {
				return err
			}

			if previous != nil && previous.Role == member.Role {
				stored = previous

				return nil
			}

			current, err := saveMember(ctx, transaction, previous, member)
			if err != nil {
				return err
			}

			change := operation
			if previous != nil {
				change.Verb = string(audit.VerbOrgMemberRoleSet)
			}

			stored = current
			target := postgres.MemberTarget(current.ID, current.OrgID, current.UserID)

			return queueAccountChange(ctx, transaction, change, target, previous, current)
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "tidb.member_add_failed", slog.String("err", databaseErrorKind(err)))

		return fmt.Errorf("add TiDB member %s to org %s: %w", member.UserID, member.OrgID, err)
	}

	member.ID, member.CreatedAt = stored.ID, stored.CreatedAt

	return nil
}

func saveMember(
	ctx context.Context,
	transaction *sql.Tx,
	previous *org.Member,
	desired *org.Member,
) (*org.Member, error) {
	if previous != nil {
		const update = "UPDATE tack.org_members SET role = ? WHERE id = ?"
		if _, err := transaction.ExecContext(
			ctx,
			update,
			desired.Role,
			previous.ID[:],
		); err != nil {
			slog.ErrorContext(
				ctx,
				"tidb.member_write_failed",
				slog.String("err", databaseErrorKind(err)),
			)

			return nil, fmt.Errorf("update TiDB member %s role: %w", previous.ID, err)
		}

		stored := *previous
		stored.Role = desired.Role

		return &stored, nil
	}

	memberID := uuid.Must(uuid.NewV7())
	const insert = "INSERT INTO tack.org_members (id, org_id, user_id, role) VALUES (?, ?, ?, ?)"
	if _, err := transaction.ExecContext(
		ctx,
		insert,
		memberID[:],
		desired.OrgID[:],
		desired.UserID[:],
		desired.Role,
	); err != nil {
		return nil, fmt.Errorf("insert TiDB member %s: %w", memberID, err)
	}

	const query = "SELECT " + memberColumns + " FROM tack.org_members WHERE id = ?"

	return readMember(ctx, transaction.QueryRowContext(ctx, query, memberID[:]))
}

// RemoveMember deletes a membership with its audit event.
//
// A missing membership returns domain.ErrNotFound.
//
// For a user with memberships in organizations A and B:
//   - Removing the membership in A does not delete the membership in B.
//   - If the audit insert fails, the transaction restores the membership in A.
func (repo *OrgMemberRepo) RemoveMember(ctx context.Context, orgID, userID uuid.UUID) error {
	operation, err := accountOperation(ctx, audit.VerbOrgMemberRemove, orgID)
	if err != nil {
		return err
	}

	err = changeTransaction(
		ctx,
		repo.db,
		func(transaction *sql.Tx) error {
			previous, err := lockMember(ctx, transaction, orgID, userID)
			if err != nil {
				return err
			}

			if previous == nil {
				return domain.ErrNotFound
			}

			const deleteQuery = "DELETE FROM tack.org_members WHERE id = ?"
			if _, err := transaction.ExecContext(ctx, deleteQuery, previous.ID[:]); err != nil {
				slog.ErrorContext(
					ctx,
					"tidb.member_remove_failed",
					slog.String("err", databaseErrorKind(err)),
				)

				return fmt.Errorf("delete TiDB member %s: %w", previous.ID, err)
			}

			target := postgres.MemberTarget(previous.ID, orgID, userID)

			return queueAccountChange(ctx, transaction, operation, target, previous, nil)
		},
	)
	if err != nil {
		return fmt.Errorf("remove TiDB member %s from org %s: %w", userID, orgID, err)
	}

	return nil
}
