package testenv

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
)

// waitForMailpit polls the readiness endpoint until it answers 200 or ctx
// ends.
func waitForMailpit(ctx context.Context, fixture MailpitFixture) error {
	for {
		_, lastErr := fixture.request(ctx, http.MethodGet, "/readyz")
		if lastErr == nil {
			return nil
		}

		slog.DebugContext(ctx, "testenv.mailpit.probe", slog.String("reason", lastErr.Error()))
		if !sleepOrDone(ctx) {
			wrapped := fmt.Errorf(
				"wait for Mailpit at %s: %s: %w",
				fixture.APIBaseURL,
				lastErr.Error(),
				ctx.Err(),
			)
			slog.ErrorContext(
				ctx,
				"testenv.mailpit.wait_failed",
				slog.String("err", wrapped.Error()),
			)

			return wrapped
		}
	}
}

// request sends one API request without a body and returns the response
// body. A status other than 200 is an error that includes the body.
func (f MailpitFixture) request(ctx context.Context, method, path string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, f.APIBaseURL+path, nil)
	if err != nil {
		slog.DebugContext(ctx, "testenv.mailpit.request_failed", slog.String("reason", err.Error()))

		return nil, fixtureFailure(
			ctx,
			"request",
			fmt.Errorf("%w %s", errBuildMailpit, method+" "+path+": "+err.Error()),
		)
	}

	response, err := (&http.Client{Timeout: mailpitRequestTimeout}).Do(request)
	if err != nil {
		slog.DebugContext(ctx, "testenv.mailpit.unavailable", slog.String("reason", err.Error()))

		return nil, fixtureFailure(
			ctx,
			"request",
			fmt.Errorf("%w %s", errSendMailpit, method+" "+path+": "+err.Error()),
		)
	}

	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, mailpitMaxResponseBytes))
	if err != nil {
		slog.DebugContext(
			ctx,
			"testenv.mailpit.response_unreadable",
			slog.String("reason", err.Error()),
		)

		return nil, fixtureFailure(
			ctx,
			"request",
			fmt.Errorf("%w %s", errReadMailpit, method+" "+path+": "+err.Error()),
		)
	}

	if response.StatusCode != http.StatusOK {
		return nil, fixtureFailure(
			ctx,
			"request",
			fmt.Errorf(
				"%w %s",
				errMailpitStatus,
				method+" "+path+" with "+response.Status+": "+string(body),
			),
		)
	}

	return body, nil
}
