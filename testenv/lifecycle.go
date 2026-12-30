package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/moby/moby/client"
)

// StopMember kills member's container and waits until the proxy reports
// the member DOWN.
//
// The member stays in the cluster inventory.
//
//	Stopped member: search-2
func (c *OpenSearchCluster) StopMember(t T, member string) {
	t.Helper()
	c.run(
		t,
		func(ctx context.Context, cli *client.Client) error {
			timeout := 0
			if _, err := cli.ContainerStop(
				ctx,
				member,
				client.ContainerStopOptions{Signal: "", Timeout: &timeout},
			); err != nil {
				slog.ErrorContext(
					ctx,
					"testenv.cluster.stop_failed",
					slog.String("err", err.Error()),
					slog.String("container", member),
				)

				return fmt.Errorf("stop OpenSearch member %s: %w", member, err)
			}

			c.stopped[member] = true

			return c.waitForProxy(ctx)
		},
	)
}

// StartMember starts member's stopped container.
//
// StartMember waits until the member answers an authenticated health
// request and the proxy reports it UP.
//
//	Running member: search-2
func (c *OpenSearchCluster) StartMember(t T, member string) {
	t.Helper()
	c.run(
		t,
		func(ctx context.Context, cli *client.Client) error {
			if _, err := cli.ContainerStart(
				ctx,
				member,
				client.ContainerStartOptions{},
			); err != nil {
				slog.ErrorContext(
					ctx,
					"testenv.cluster.restart_failed",
					slog.String("err", err.Error()),
					slog.String("container", member),
				)

				return fmt.Errorf("start OpenSearch member %s: %w", member, err)
			}

			delete(c.stopped, member)
			if err := waitForOpenSearchHealth(ctx, c.memberFixture(member)); err != nil {
				return err
			}

			return c.waitForProxy(ctx)
		},
	)
}

// Members returns the container names of every joined member in join
// order.
//
// Members includes containers that StopMember stopped.
//
//	["search-1", "search-2"]
func (c *OpenSearchCluster) Members() []string {
	return slices.Clone(c.members)
}
