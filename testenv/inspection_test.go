//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"goodkind.io/tack/testenv"
)

func TestMacRunnerDockerFixtureDiskInspectionFailure(t *testing.T) {
	options, docker, _ := macOwnershipFixture(t, "DiskKilled")
	originalHome := os.Getenv("HOME")
	fixtureHome, err := os.MkdirTemp("/tmp", "tack-docker-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(fixtureHome) })
	inspectionSocket := filepath.Join(fixtureHome, ".docker/run/docker.sock")
	rawSocket := filepath.Join(
		fixtureHome,
		"Library/Containers/com.docker.docker/Data/docker.raw.sock",
	)
	for _, directory := range []string{filepath.Dir(inspectionSocket), filepath.Dir(rawSocket)} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(
		filepath.Join(originalHome, "Library/Containers/com.docker.docker/Data/docker.raw.sock"),
		rawSocket,
	); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", inspectionSocket)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(
				ctx,
				"unix",
				filepath.Join(originalHome, ".docker/run/docker.sock"),
			)
		},
	}
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{
		Scheme: "http",
		Host:   "docker",
	})
	proxy.Transport = transport
	proxy.FlushInterval = -1
	var failedInspections atomic.Int32
	server := &http.Server{
		Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.Method == http.MethodGet &&
				strings.Contains(request.URL.Path, "/volumes/tack-testenv-opensearch-disk-") &&
				strings.HasSuffix(request.URL.Path, "-data") {
				failedInspections.Add(1)
				http.Error(
					writer,
					"injected volume inspection failure",
					http.StatusServiceUnavailable,
				)
				return
			}
			proxy.ServeHTTP(writer, request)
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close(); transport.CloseIdleConnections() })
	t.Setenv("HOME", fixtureHome)
	result, runErr := testenv.RunMacTests(t.Context(), options)
	summary := macOwnershipEvidence(t, options.EvidenceDirectory)
	macRecoverInspectionFixture(t, docker, summary)
	if failedInspections.Load() == 0 || runErr == nil || result.ExitCode != 1 ||
		!strings.Contains(runErr.Error(), "injected volume inspection failure") {
		t.Errorf(
			"inspection failure result=%+v error=%v requests=%d",
			result,
			runErr,
			failedInspections.Load(),
		)
	}
	if summary.Attribution || summary.Cleanup || summary.FullCleanup {
		t.Errorf("inspection failure reported complete cleanup: %+v", summary)
	}
	if len(summary.Fixtures.Containers) != 1 {
		t.Fatalf("expected one retained disk helper, got %d", len(summary.Fixtures.Containers))
	}
	for id, fixture := range summary.Fixtures.Containers {
		name := fixture.Name + "-data"
		proven, candidate := summary.Fixtures.Volumes[name]
		preserved := summary.Fixtures.Preserved["volume:"+name]
		if !candidate || proven || !preserved.Incomplete || fixture.Absent {
			t.Errorf(
				"failed inspection did not preserve the data volume and helper: %+v",
				summary.Fixtures,
			)
		}
		if _, err := docker.ContainerInspect(
			t.Context(),
			id,
			client.ContainerInspectOptions{},
		); err != nil {
			t.Errorf("disk helper is absent: %v", err)
		}
		if _, err := docker.VolumeInspect(
			t.Context(),
			name,
			client.VolumeInspectOptions{},
		); err != nil {
			t.Errorf("data volume is absent: %v", err)
		}
	}
}
