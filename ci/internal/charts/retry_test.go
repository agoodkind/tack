package charts

import (
	"errors"
	"fmt"
	"testing"
	"testing/synctest"

	"helm.sh/helm/v4/pkg/registry"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/errdef"
)

func TestRetryChartPush(t *testing.T) {
	t.Parallel()

	missing := fmt.Errorf("manifest digest: %w", errdef.ErrNotFound)
	const destination = oras.CopyErrorOriginDestination

	for _, test := range []struct {
		name         string
		operation    string
		origin       oras.CopyErrorOrigin
		cause        error
		failures     int
		wantAttempts int
	}{
		{"manifest becomes visible", "Tag", destination, missing, 1, 2},
		{"manifest stays missing", "Tag", destination, missing, maxPushAttempts, maxPushAttempts},
		{"missing source", "Tag", oras.CopyErrorOriginSource, missing, 1, 1},
		{"missing upload", "Push", destination, missing, 1, 1},
		{"invalid tag", "Tag", destination, errdef.ErrInvalidReference, 1, 1},
	} {
		t.Run(
			test.name,
			func(t *testing.T) {
				t.Parallel()

				synctest.Test(
					t,
					func(t *testing.T) {
						attempts := 0
						published := &registry.PushResult{Ref: "example.org/tack:1.0.0"}
						failure := &oras.CopyError{
							Op:     test.operation,
							Origin: test.origin,
							Err:    test.cause,
						}
						push := func() (*registry.PushResult, error) {
							attempts++
							if attempts <= test.failures {
								return nil, failure
							}

							return published, nil
						}

						result, err := retryChartPush(t.Context(), published.Ref, push)
						if attempts != test.wantAttempts {
							t.Fatalf("got %d attempts, want %d", attempts, test.wantAttempts)
						}

						if test.failures < test.wantAttempts {
							if err != nil || result != published {
								t.Fatalf("expected published chart, got %v, %v", result, err)
							}
						} else if !errors.Is(err, failure) {
							t.Fatalf("expected %v, got %v", failure, err)
						}
					},
				)
			},
		)
	}
}
