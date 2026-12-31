package release

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cenkalti/backoff/v7"
	"github.com/google/go-containerregistry/pkg/v1/types"
)

func TestResolveDigestRetries(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		status   int
		attempts int32
		recover  bool
	}{
		{"delayed tag", http.StatusNotFound, 2, true},
		{"missing tag", http.StatusNotFound, 5, false},
		{"unauthorized", http.StatusUnauthorized, 1, false},
		{"invalid request", http.StatusBadRequest, 1, false},
		{"registry unavailable", http.StatusServiceUnavailable, 5, false},
		{"rate limit", http.StatusTooManyRequests, 2, true},
	} {
		t.Run(
			tc.name,
			func(t *testing.T) {
				t.Parallel()

				digest := "sha256:" + strings.Repeat("a", 64)
				var requests atomic.Int32

				server := httptest.NewServer(
					http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if r.URL.Path == "/v2/" {
							w.WriteHeader(http.StatusOK)

							return
						}

						if requests.Add(1) == 1 || !tc.recover {
							w.WriteHeader(tc.status)

							return
						}

						w.Header().Set("Docker-Content-Digest", digest)
						w.Header().Set("Content-Type", string(types.OCIImageIndex))
						w.Header().Set("Content-Length", "100")
						w.WriteHeader(http.StatusOK)
					}),
				)
				t.Cleanup(server.Close)

				client := NewClient(server.Client().Transport, "", "")
				client.newBackOff = func() backoff.BackOff { return &backoff.ZeroBackOff{} }
				repo := server.Listener.Addr().String() + "/agoodkind/tack-ops"
				got, err := client.ResolveDigest(t.Context(), repo, "release")
				if (err == nil) != tc.recover || (tc.recover && got != digest) {
					t.Fatalf("got digest %q and error %v, want success %t", got, err, tc.recover)
				}

				if requests.Load() != tc.attempts {
					t.Fatalf("got %d requests, want %d", requests.Load(), tc.attempts)
				}
			},
		)
	}
}
