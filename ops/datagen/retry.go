package datagen

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/adapters/tidb"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/domain/org"
)

func (r searchRun) replayAcross(ctx context.Context, drivers []*Driver) error {
	first, err := callSearch(ctx, drivers[0], r.identities(), r.token, r.entry, accessPhrase, "")
	if err != nil {
		return err
	}
	if first.Cursor == "" {
		return loggedError(
			ctx,
			"qa datagen: replay across endpoints",
			errors.New("first page returned no continuation cursor"),
		)
	}
	second, err := callSearch(
		ctx,
		drivers[1],
		r.identities(),
		r.token,
		r.entry,
		accessPhrase,
		first.Cursor,
	)
	if err != nil {
		return err
	}
	replayed, err := callSearch(
		ctx,
		drivers[0],
		r.identities(),
		r.token,
		r.entry,
		accessPhrase,
		first.Cursor,
	)
	if err != nil {
		return err
	}
	if len(
		second.IDs,
	) == 0 || !slices.Equal(second.IDs, replayed.IDs) || second.Cursor != replayed.Cursor {
		return loggedError(
			ctx,
			"qa datagen: replay across endpoints",
			fmt.Errorf(
				"replayed page returned %v with cursor %q, want %v with cursor %q",
				replayed.IDs,
				replayed.Cursor,
				second.IDs,
				second.Cursor,
			),
		)
	}
	return nil
}

func (r searchRun) revokeAcross(
	ctx context.Context,
	cfg *config.Config,
	drivers []*Driver,
	workspace WorkspaceIdentity,
) error {
	actor := workspace.Actors[revokedActorIndex]
	first, err := callSearch(
		ctx,
		drivers[0],
		r.identities(),
		actor.Token,
		r.entry,
		accessPhrase,
		"",
	)
	if err != nil {
		return err
	}
	if first.Cursor == "" {
		return loggedError(
			ctx,
			"qa datagen: revoke across endpoints",
			errors.New("member search returned no continuation cursor"),
		)
	}
	pool, err := tidb.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return loggedError(ctx, "qa datagen: open tidb for revocation", err)
	}
	defer func() { _ = pool.Close() }()
	members := tidb.NewOrgMemberRepo(pool)
	member, err := findOrgMember(ctx, members, workspace.OrgID, actor.UserID)
	if err != nil {
		return err
	}
	if err := members.RemoveMember(ctx, workspace.OrgID, actor.UserID); err != nil {
		return loggedError(ctx, "qa datagen: remove member "+actor.UserID.String(), err)
	}
	// Both processes must check refusal before this function restores membership.
	var refusalErr error
	for _, driver := range drivers {
		endpointRun := r
		endpointRun.driver = driver
		refusalErr = errors.Join(
			refusalErr,
			endpointRun.requireRevoked(ctx, actor.Token, first.Cursor),
		)
	}
	restored := &org.Member{
		ID:        uuid.Nil,
		OrgID:     member.OrgID,
		UserID:    member.UserID,
		Role:      member.Role,
		CreatedAt: time.Time{},
	}
	if err := members.AddMember(context.WithoutCancel(ctx), restored); err != nil {
		joined := errors.Join(
			refusalErr,
			fmt.Errorf("qa datagen: restore member %s: %w", actor.UserID, err),
		)
		slog.ErrorContext(
			ctx,
			"qa.datagen.member_restore_failed",
			slog.String("user_id", actor.UserID.String()),
			slog.String("err", joined.Error()),
		)
		return joined
	}
	return refusalErr
}
