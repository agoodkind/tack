package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/telemetry"
)

// serveRead records the access attempt before calling the handler.
func (recorder *RequestRecorder) serveRead(
	writer http.ResponseWriter,
	request *http.Request,
	read requestRead,
	next http.Handler,
) {
	if !recorder.record(writer, request, read, audit.NoOutcome()) {
		return
	}

	ctx := audit.WithReadCollector(request.Context())
	capture := newResponseCapture()
	next.ServeHTTP(capture, request.WithContext(ctx))
	decision := audit.ReadDecision(ctx)
	if decision.Outcome == "" {
		decision = statusOutcome(capture.status)
	}

	if decision.Outcome == audit.OutcomeRefused &&
		!recorder.record(writer, request, read, decision) {
		return
	}

	capture.release(writer, capture.body.Bytes())
}

// respond records an access decision before returning the response.
func (recorder *RequestRecorder) respond(
	writer http.ResponseWriter,
	request *http.Request,
	read requestRead,
	capture *responseCapture,
	decision audit.OutcomeDetails,
) {
	if recorder.record(writer, request, read, decision) {
		capture.release(writer, capture.body.Bytes())
	}
}

func (recorder *RequestRecorder) record(
	writer http.ResponseWriter,
	request *http.Request,
	read requestRead,
	decision audit.OutcomeDetails,
) bool {
	events := read.events(decision)
	for _, event := range events {
		if err := audit.ValidateEvent(event); err != nil {
			recordingUnavailable(request.Context(), writer, read, err)

			return false
		}
	}

	ctx := request.Context()
	if decision.Outcome == audit.OutcomeRefused {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), refusalWriteTimeout)
		defer cancel()
	}

	if err := recorder.store.WriteOutboxBatch(ctx, events); err != nil {
		recordingUnavailable(request.Context(), writer, read, err)

		return false
	}

	return true
}

// recordingUnavailable logs the recording failure and answers with 503.
func recordingUnavailable(
	ctx context.Context,
	writer http.ResponseWriter,
	read requestRead,
	err error,
) {
	if err == nil {
		err = fmt.Errorf("read %s %w", read.operationID, errDidNotProduceAResponse)
	}

	telemetry.L(ctx).ErrorContext(
		ctx,
		"mcp.audit_request.not_recorded",
		slog.String("operation_id", read.operationID.String()),
		slog.String("verb", string(read.operation.verb)),
		slog.String("err", err.Error()),
	)
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusServiceUnavailable)
	_, _ = writer.Write([]byte(recordingUnavailableBody))
}

// unauthenticatedActor returns the actor of a request before
// authentication.
func unauthenticatedActor(ctx context.Context) audit.Actor {
	return audit.Actor{
		Type:          audit.ActorUnauthenticated,
		ID:            uuid.Nil,
		Email:         "",
		Name:          "",
		SessionID:     "",
		IP:            "",
		UserAgent:     "",
		RequestID:     telemetry.RequestID(ctx),
		APITokenLabel: "",
	}
}

// userActor returns the verified user actor of an authenticated request.
func userActor(ctx context.Context, userID uuid.UUID) audit.Actor {
	return audit.Actor{
		Type:          audit.ActorUser,
		ID:            userID,
		Email:         "",
		Name:          "",
		SessionID:     "",
		IP:            "",
		UserAgent:     "",
		RequestID:     telemetry.RequestID(ctx),
		APITokenLabel: "",
	}
}
