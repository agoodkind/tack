package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/telemetry"
)

// DevBearer is a shim for development: accepts any UUID in the Authorization
// header directly as a user ID, bypassing the token table entirely.
//
// Only active when env=development. It refuses a request with 503 when the
// recorder refuses the auth event, as Bearer does.
//
//	401 Unauthorized
func DevBearer(orgs OrgLister, recorder audit.Recorder) func(http.Handler) http.Handler {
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

			userID, err := uuid.Parse(raw)
			if err != nil {
				noteRejection(request.Context(), RejectionDevIdentityInvalid)
				unauthorized(writer, "dev mode: Authorization header must be a UUID")

				return
			}

			ctx := withAuthenticatedUser(request.Context(), userID)
			ctx, soleOrg := attachMembership(ctx, orgs, userID)
			actor := audit.Actor{
				Type:          audit.ActorUser,
				ID:            userID,
				APITokenLabel: "dev",
				Email:         "",
				Name:          "",
				SessionID:     "",
				IP:            "",
				UserAgent:     "",
				RequestID:     "",
			}
			event := tokenUsedEvent(ctx, startedAt, actor, soleOrg, userTarget(userID), uuid.Nil)
			if err := emitAuthAudit(ctx, recorder, request, event); err != nil {
				auditUnavailable(writer)

				return
			}

			next.ServeHTTP(writer, request.WithContext(ctx))
		})
	}
}

// isUnauthenticated reports whether a token lookup refused the token, as
// distinct from failing to answer, through any wrapping a cache added.
func isUnauthenticated(err error) bool {
	return errors.Is(err, domain.ErrUnauthenticated)
}

func extractBearer(r *http.Request) string {
	v := r.Header.Get("Authorization")
	if !strings.HasPrefix(v, "Bearer ") {
		return ""
	}

	return strings.TrimPrefix(v, "Bearer ")
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}

func unauthorized(w http.ResponseWriter, msg string) {
	writeJSONError(w, http.StatusUnauthorized, msg)
}

// authUnavailable returns HTTP 503 with a JSON body when the token check
// cannot answer. For example, the server may be unable to connect to the
// ledger.
func authUnavailable(w http.ResponseWriter) {
	writeJSONError(w, http.StatusServiceUnavailable, "authentication unavailable")
}

// auditUnavailable answers 503 with a JSON body when the audit recorder did
// not accept the auth event of an authenticated request.
func auditUnavailable(w http.ResponseWriter) {
	writeJSONError(w, http.StatusServiceUnavailable, "audit recording unavailable")
}

func withAuthenticatedUser(ctx context.Context, userID uuid.UUID) context.Context {
	ctx = WithUser(ctx, userID)

	return telemetry.WithTraceLogger(ctx, slog.String("user_id", userID.String()))
}
