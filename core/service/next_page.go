package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/searchaccess"
	"goodkind.io/tack/core/telemetry"
)

// callerAccess compiles the caller's current opaque keys under version from
// current membership.
func (s *SearchQueryService) callerAccess(
	ctx context.Context,
	request SearchRequest,
	authority uuid.UUID,
	version string,
) (searchdomain.AccessFilter, error) {
	filter, err := s.ports.Access.Query(
		ctx,
		searchaccess.AccessRequest{
			Version:             version,
			PrincipalID:         request.PrincipalID,
			AuthorityID:         authority,
			EntryPointID:        request.EntryPointID,
			MemberOrganizations: request.MemberOrganizations,
		},
	)
	if err != nil {
		return searchdomain.AccessFilter{}, queryFailure(
			ctx,
			"compile caller access",
			request.SessionID,
			err,
		)
	}

	return filter, nil
}

func (s *SearchQueryService) continueSession(
	ctx context.Context,
	request SearchRequest,
	session searchdomain.Session,
	authority uuid.UUID,
	current searchdomain.Query,
) (SearchPage, error) {
	filter := current.Access
	binding := searchdomain.SessionBinding(
		request.PrincipalID,
		authority,
		request.EntryPointID,
		current,
	)
	if binding != session.Binding || request.Version > session.Version {
		return SearchPage{}, queryFailure(
			ctx,
			"verify search session",
			session.ID,
			searchdomain.ErrSessionMismatch,
		)
	}

	if session.Closing || session.Expired(s.clock.Now()) {
		return SearchPage{}, s.refuseExpired(ctx, session)
	}

	if request.Version < session.Version {
		return s.replay(ctx, session, request.Version, filter)
	}

	if session.Complete {
		return SearchPage{}, queryFailure(
			ctx,
			"verify search session",
			session.ID,
			searchdomain.ErrSessionExpired,
		)
	}

	return s.advance(ctx, session, filter)
}

// queryFailure wraps err. Expected caller and session outcomes log at Info.
// Storage, engine, and policy failures log at Error.
func queryFailure(ctx context.Context, operation string, sessionID uuid.UUID, err error) error {
	wrapped := fmt.Errorf("search %s: %w", operation, err)

	expected := []error{
		searchdomain.ErrInvalidQuery,
		searchdomain.ErrSessionChanged,
		searchdomain.ErrSessionExpired,
		searchdomain.ErrSessionNotFound,
		searchdomain.ErrSessionMismatch,
		searchdomain.ErrSnapshotLost,
		searchdomain.ErrNoServingIndex,
		searchaccess.ErrAccessDenied,
	}
	for _, outcome := range expected {
		if errors.Is(err, outcome) {
			telemetry.L(ctx).InfoContext(
				ctx,
				"search.query.refused",
				slog.String("reason", wrapped.Error()),
				slog.String("session_id", sessionID.String()),
			)

			return wrapped
		}
	}

	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.query.failed",
		slog.String("err", wrapped.Error()),
		slog.String("session_id", sessionID.String()),
	)

	return wrapped
}
