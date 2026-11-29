package tidb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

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

// NewOrgMemberRepo creates a TiDB organization membership repository.
func NewOrgMemberRepo(db *sql.DB) *OrgMemberRepo {
	return &OrgMemberRepo{db: db}
}

const memberColumns = "id, org_id, user_id, role, created_at"

// AddMember adds a membership or changes its role with an audit event in
// the same transaction. An unchanged role leaves the stored row intact.
func (repo *OrgMemberRepo) AddMember(ctx context.Context, member *org.Member) error {
	operation, err := accountOperation(ctx, audit.VerbOrgMemberAdd, member.OrgID)
	if err != nil {
		return err
	}

	var stored *org.Member
	err = changeTransaction(ctx, repo.db, func(tx *sql.Tx) error {
		previous, err := lockMember(ctx, tx, member.OrgID, member.UserID)
		if err != nil {
			return err
		}
		if previous != nil && previous.Role == member.Role {
			stored = previous
			return nil
		}

		current, err := saveMember(ctx, tx, previous, member)
		if err != nil {
			return err
		}

		change := operation
		if previous != nil {
			change.Verb = string(audit.VerbOrgMemberRoleSet)
		}

		stored = current
		target := postgres.MemberTarget(current.ID, current.OrgID, current.UserID)
		return queueAccountChange(ctx, tx, change, target, previous, current)
	})
	if err != nil {
		return fmt.Errorf("add TiDB member %s to org %s: %w", member.UserID, member.OrgID, err)
	}

	member.ID, member.CreatedAt = stored.ID, stored.CreatedAt
	return nil
}

func saveMember(ctx context.Context, tx *sql.Tx, previous, desired *org.Member) (*org.Member, error) {
	if previous != nil {
		const update = "UPDATE tack.org_members SET role = ? WHERE id = ?"
		if _, err := tx.ExecContext(ctx, update, desired.Role, previous.ID[:]); err != nil {
			return nil, err
		}

		stored := *previous
		stored.Role = desired.Role
		return &stored, nil
	}

	id := uuid.Must(uuid.NewV7())
	const insert = "INSERT INTO tack.org_members (id, org_id, user_id, role) VALUES (?, ?, ?, ?)"
	if _, err := tx.ExecContext(ctx, insert, id[:], desired.OrgID[:], desired.UserID[:], desired.Role); err != nil {
		return nil, err
	}

	const query = "SELECT " + memberColumns + " FROM tack.org_members WHERE id = ?"
	return readMember(tx.QueryRowContext(ctx, query, id[:]))
}

// RemoveMember removes a membership and enqueues its audit event atomically.
func (repo *OrgMemberRepo) RemoveMember(ctx context.Context, orgID, userID uuid.UUID) error {
	operation, err := accountOperation(ctx, audit.VerbOrgMemberRemove, orgID)
	if err != nil {
		return err
	}

	err = changeTransaction(ctx, repo.db, func(tx *sql.Tx) error {
		previous, err := lockMember(ctx, tx, orgID, userID)
		if err != nil {
			return err
		}
		if previous == nil {
			return domain.ErrNotFound
		}

		const deleteQuery = "DELETE FROM tack.org_members WHERE id = ?"
		if _, err := tx.ExecContext(ctx, deleteQuery, previous.ID[:]); err != nil {
			return err
		}

		target := postgres.MemberTarget(previous.ID, orgID, userID)
		return queueAccountChange(ctx, tx, operation, target, previous, nil)
	})
	if err != nil {
		return fmt.Errorf("remove TiDB member %s from org %s: %w", userID, orgID, err)
	}
	return nil
}

func lockMember(ctx context.Context, tx *sql.Tx, orgID, userID uuid.UUID) (*org.Member, error) {
	const query = "SELECT " + memberColumns + " FROM tack.org_members WHERE org_id = ? AND user_id = ? FOR UPDATE"
	record, err := readMember(tx.QueryRowContext(ctx, query, orgID[:], userID[:]))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return record, err
}

// ListMembers reads the membership records for an organization.
func (repo *OrgMemberRepo) ListMembers(ctx context.Context, orgID uuid.UUID) ([]*org.Member, error) {
	const query = "SELECT " + memberColumns + " FROM tack.org_members WHERE org_id = ?"
	rows, err := repo.db.QueryContext(ctx, query, orgID[:])
	if err != nil {
		return nil, fmt.Errorf("list TiDB members for org %s: %w", orgID, err)
	}
	defer func() { _ = rows.Close() }()

	var records []*org.Member
	for rows.Next() {
		record, err := readMember(rows)
		if err != nil {
			return nil, fmt.Errorf("read TiDB member for org %s: %w", orgID, err)
		}

		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list TiDB members for org %s: %w", orgID, err)
	}
	return records, nil
}

// ListOrgIDsForUser reads the organization IDs that a user belongs to.
func (repo *OrgMemberRepo) ListOrgIDsForUser(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	const query = "SELECT org_id FROM tack.org_members WHERE user_id = ?"
	rows, err := repo.db.QueryContext(ctx, query, userID[:])
	if err != nil {
		return nil, fmt.Errorf("list TiDB orgs for user %s: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read TiDB org for user %s: %w", userID, err)
		}

		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list TiDB orgs for user %s: %w", userID, err)
	}
	return ids, nil
}

func readMember(row scanner) (*org.Member, error) {
	record := new(org.Member)
	if err := row.Scan(&record.ID, &record.OrgID, &record.UserID, &record.Role, &record.CreatedAt); err != nil {
		return nil, err
	}
	return record, nil
}
