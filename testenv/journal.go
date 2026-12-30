package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

// MemberLogTail reads a bounded, timestamped log excerpt for a joined
// member. It uses a fresh deadline because the test context may already be
// canceled.
//
// A test can include the returned text in a failure report.
//
//	Expected error: search-3 is not joined to the cluster.
func (c *OpenSearchCluster) MemberLogTail(ctx context.Context, member string) (string, error) {
	if !slices.Contains(c.members, member) {
		return "", fmt.Errorf("%w %s is not joined to cluster %s", errMember, member, c.name)
	}

	readContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), clusterLogTimeout)
	defer cancel()
	cli, err := dockerClient(readContext)
	if err != nil {
		return "", err
	}

	defer func() { _ = cli.Close() }()
	stream, err := cli.ContainerLogs(
		readContext,
		member,
		client.ContainerLogsOptions{
			ShowStdout: true,
			ShowStderr: true,
			Timestamps: true,
			Follow:     false,
			Tail:       clusterLogLines,
		},
	)
	if err != nil {
		slog.WarnContext(
			readContext,
			"testenv.cluster.logs_unavailable",
			slog.String("member", member),
			slog.String("reason", err.Error()),
		)

		return "", fmt.Errorf("read logs for member %s: %w", member, err)
	}

	defer func() { _ = stream.Close() }()
	stopClose := context.AfterFunc(readContext, func() { _ = stream.Close() })
	defer stopClose()
	var output clusterLogWriter
	_, err = stdcopy.StdCopy(&output, &output, stream)
	if err != nil {
		slog.WarnContext(
			readContext,
			"testenv.cluster.logs_unreadable",
			slog.String("member", member),
			slog.String("reason", err.Error()),
		)

		return output.String(), fmt.Errorf("read bounded logs for member %s: %w", member, err)
	}

	return output.String(), nil
}

// MemberEndpoint returns the HTTPS endpoint the proxy uses for member.
//
// The proxy connects directly to the member by name.
//
//	search-2 -> https://search-2:9200
func (c *OpenSearchCluster) MemberEndpoint(member string) string {
	return "https://" + member + ":9200"
}

// run calls step with a Docker client and a context that ends at the
// provisioning deadline. It fails t with the error when step fails.
func (c *OpenSearchCluster) run(testCase T, step func(context.Context, *client.Client) error) {
	testCase.Helper()
	skipWhenShort(testCase)
	skipWithoutSearchCluster(testCase)
	ctx, cancel := context.WithTimeout(testCase.Context(), provisionTimeout)
	defer cancel()
	cli, err := dockerClient(ctx)
	if err == nil {
		err = step(ctx, cli)
		_ = cli.Close()
	}

	if err != nil {
		_, _ = fmt.Fprintf(testCase.Output(), "testenv: %v\n", err)
		testCase.FailNow()
	}
}
