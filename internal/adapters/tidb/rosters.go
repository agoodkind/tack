package tidb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain/org"
)

// ListMembers reads the membership records for an organization.
//
// Each record includes the user ID and role.
//
// For an organization with Alex at role 15 and Sam at role 20:
//   - Both membership records appear, with their respective roles.
//   - The query does not guarantee which member appears first.
func (repo *OrgMemberRepo) ListMembers(
	ctx context.Context,
	orgID uuid.UUID,
) ([]*org.Member, error) {
	const query = "SELECT " + memberColumns + " FROM tack.org_members WHERE org_id = ?"
	rows, err := repo.db.QueryContext(ctx, query, orgID[:])
	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.member_list_failed",
			slog.String("err", databaseErrorKind(err)),
		)

		return nil, fmt.Errorf("list TiDB members for org %s: %w", orgID, err)
	}

	defer func() { _ = rows.Close() }()

	var records []*org.Member

	for rows.Next() {
		record := new(org.Member)
		if err := rows.Scan(
			&record.ID,
			&record.OrgID,
			&record.UserID,
			&record.Role,
			&record.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("read TiDB member for org %s: %w", orgID, err)
		}

		records = append(records, record)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list TiDB members for org %s: %w", orgID, err)
	}

	return records, nil
}

// ListOrgIDsForUser reads a user's organization IDs.
//
// The authorization layer uses these IDs to check organization access.
//
// For a user with memberships in organizations A and B:
//   - The result includes both organization IDs without their roles.
//   - Removing the membership in A leaves only B in the next result.
func (repo *OrgMemberRepo) ListOrgIDsForUser(
	ctx context.Context,
	userID uuid.UUID,
) ([]uuid.UUID, error) {
	const query = "SELECT org_id FROM tack.org_members WHERE user_id = ?"
	rows, err := repo.db.QueryContext(ctx, query, userID[:])
	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.member_org_list_failed",
			slog.String("err", databaseErrorKind(err)),
		)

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

func lockMember(
	ctx context.Context,
	transaction *sql.Tx,
	orgID uuid.UUID,
	userID uuid.UUID,
) (*org.Member, error) {
	const query = "SELECT " + memberColumns + " FROM tack.org_members WHERE org_id = ? AND user_id = ? FOR UPDATE"
	record, err := readMember(ctx, transaction.QueryRowContext(ctx, query, orgID[:], userID[:]))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	return record, err
}

func readMember(ctx context.Context, row *sql.Row) (*org.Member, error) {
	record := new(org.Member)
	if err := row.Scan(
		&record.ID,
		&record.OrgID,
		&record.UserID,
		&record.Role,
		&record.CreatedAt,
	); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.ErrorContext(
				ctx,
				"tidb.member_scan_failed",
				slog.String("err", databaseErrorKind(err)),
			)
		}

		return nil, fmt.Errorf("scan TiDB member: %w", err)
	}

	return record, nil
}
