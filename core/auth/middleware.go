package auth

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/token"
	"goodkind.io/tack/core/telemetry"
)

// TokenValidator is the minimal interface the middleware needs.
type TokenValidator interface {
	Validate(ctx context.Context, raw string) (*token.Token, error)
}

// OrgLister resolves the orgs a user belongs to, so auth events carry the
// actor's org instead of the nil org (TACK-461).
type OrgLister interface {
	ListOrgIDsForUser(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

// attachMembership reads the actor's org memberships once per request,
// attaches the set to the context for the handlers behind the middleware,
// and returns the actor's sole org for the auth event. It returns [uuid.Nil]
// when the actor belongs to zero or several orgs, and the auth event then
// uses the system org. A lookup failure attaches nothing and returns
// [uuid.Nil] without failing the request. The MCP handler then makes its own
// lookup and fails closed (TACK-503).
func attachMembership(
	ctx context.Context,
	orgs OrgLister,
	userID uuid.UUID,
) (context.Context, uuid.UUID) {
	if orgs == nil {
		return ctx, uuid.Nil
	}

	ids, err := orgs.ListOrgIDsForUser(ctx, userID)
	if err != nil {
		slog.WarnContext(
			ctx,
			"auth.org_stamp_failed",
			slog.String("user_id", userID.String()),
			slog.String("err", err.Error()),
		)

		return ctx, uuid.Nil
	}

	ctx = WithOrgMembership(ctx, ids)
	if len(ids) == 1 {
		return ctx, ids[0]
	}

	return ctx, uuid.Nil
}

// Bearer returns HTTP middleware that requires a valid API token.
//
// On success it injects the user ID into the request context. A missing or
// refused token receives HTTP 401 with a JSON body. When the token check
// cannot answer, the middleware returns HTTP 503 with a JSON body and does
// not call next. It records the auth event with recorder. The recorder is
// the audit recorder of the runtime graph that serves the request. When
// recorder refuses the event, the middleware returns HTTP 503 with a JSON
// body and does not call next. A nil recorder refuses every event.
//
//	401 Unauthorized
func Bearer(
	tokens TokenValidator,
	orgs OrgLister,
	recorder audit.Recorder,
) func(http.Handler) http.Handler {
	if recorder == nil {
		recorder = audit.UnwiredRecorder{}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			startedAt := clock.Now()
			raw := extractBearer(request)
			if raw == "" {
				noteRejection(request.Context(), RejectionMissingAuthorization)
				unauthorized(writer, "missing Authorization header")

				return
			}

			token, err := tokens.Validate(request.Context(), raw)
			if err != nil {
				if isUnauthenticated(err) {
					noteRejection(request.Context(), RejectionBearerRefused)
					unauthorized(writer, "invalid or expired token")

					return
				}

				noteRejection(request.Context(), RejectionBearerCheckFailed)
				telemetry.L(request.Context()).Error("token validate", "err", err)
				authUnavailable(writer)

				return
			}

			ctx := withAuthenticatedUser(request.Context(), token.UserID)
			ctx, soleOrg := attachMembership(ctx, orgs, token.UserID)
			actor := audit.Actor{
				Type:          audit.ActorUser,
				ID:            token.UserID,
				APITokenLabel: hashBearer(raw),

				Email:     "",
				Name:      "",
				SessionID: "",
				IP:        "",
				UserAgent: "",
				RequestID: "",
			}
			event := tokenUsedEvent(
				ctx,
				startedAt,
				actor,
				soleOrg,
				tokenTarget(token.ID, token.Label),
				token.ID,
			)
			if err := emitAuthAudit(ctx, recorder, request, event); err != nil {
				auditUnavailable(writer)

				return
			}

			next.ServeHTTP(writer, request.WithContext(ctx))
		})
	}
}
