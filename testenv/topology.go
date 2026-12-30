package testenv

import (
	"context"
	"time"

	"github.com/moby/moby/client"
)

const (
	clusterLogLines    = "40"
	clusterLogMaxBytes = 16 * 1024
	clusterLogTimeout  = 10 * time.Second
)

type clusterLogWriter struct {
	data      []byte
	truncated bool
}

func (w *clusterLogWriter) Write(chunk []byte) (int, error) {
	length := len(chunk)
	if length >= clusterLogMaxBytes {
		w.data = append(w.data[:0], chunk[length-clusterLogMaxBytes:]...)
		w.truncated = true

		return length, nil
	}

	if len(w.data)+length > clusterLogMaxBytes {
		drop := len(w.data) + length - clusterLogMaxBytes
		w.data = append(w.data[:0], w.data[drop:]...)
		w.truncated = true
	}

	w.data = append(w.data, chunk...)

	return length, nil
}

func (w *clusterLogWriter) String() string {
	if w.truncated {
		return "[older log bytes omitted]\n" + string(w.data)
	}

	return string(w.data)
}

// OpenSearchCluster is one disposable OpenSearch cluster behind a real
// Traefik proxy. Clients use the proxy as their only endpoint, as the
// application in each environment uses that environment's search proxy.
// Members join in a planned order up to the planned count.
type OpenSearchCluster struct {
	// Fixture stores the proxy endpoint, the cluster CA, and the admin login.
	Fixture OpenSearchFixture
	// name is the cluster name and the backend name that every member
	// certificate includes and the proxy verifies.
	name      string
	planned   []string
	members   []string
	stopped   map[string]bool
	proxy     string
	authority clusterAuthority
	users     []byte
	// refusedPath is the URL path prefix for the refused route.
	// The proxy configuration omits that route when refusedPath is empty.
	refusedPath string
}

// StartOpenSearchCluster starts the first of planned members and the proxy
// in front of it. It returns once an authenticated health request through
// the proxy succeeds.
//
// Reserve enough capacity for the members the test will add.
//
//	Planned members: 3
func StartOpenSearchCluster(testCase T, planned int) *OpenSearchCluster {
	testCase.Helper()
	cluster := &OpenSearchCluster{
		Fixture: OpenSearchFixture{
			Endpoint:  "",
			CA:        "",
			Username:  "",
			Password:  "",
			Container: "",
		},
		name:        "",
		planned:     nil,
		members:     nil,
		stopped:     map[string]bool{},
		proxy:       "",
		authority:   clusterAuthority{certificate: nil, key: nil, pem: nil},
		users:       nil,
		refusedPath: "",
	}
	cluster.run(
		testCase,
		func(ctx context.Context, cli *client.Client) error {
			return cluster.start(ctx, cli, planned)
		},
	)

	return cluster
}

// AddMember starts the next planned member, waits until the cluster lists
// it and the proxy reports it UP, and returns its container name.
//
// Use the returned name to stop or restart the new member.
//
//	Member name: search-2
func (c *OpenSearchCluster) AddMember(t T) string {
	t.Helper()
	member := ""
	c.run(
		t,
		func(ctx context.Context, cli *client.Client) error {
			joined, err := c.join(ctx, cli)
			if err != nil {
				return err
			}

			member = joined
			if err := writeContainerFile(
				ctx,
				cli,
				c.proxy,
				traefikDynamicPath,
				c.proxyConfig(),
			); err != nil {
				return err
			}

			if err := c.waitForProxy(ctx); err != nil {
				return err
			}

			return c.waitForClusterSize(ctx)
		},
	)

	return member
}
