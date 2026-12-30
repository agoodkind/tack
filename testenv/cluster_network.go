package testenv

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// removeLedgerClusterNetwork detaches the container with ID selfID from
// network name when selfID is set, then removes the network. A network or an
// endpoint already gone counts as removed.
func removeLedgerClusterNetwork(
	ctx context.Context,
	cli *client.Client,
	name string,
	selfID string,
) error {
	var failures []error
	if selfID != "" {
		_, err := cli.NetworkDisconnect(
			ctx,
			name,
			client.NetworkDisconnectOptions{Container: selfID, Force: true},
		)
		if err != nil && !cerrdefs.IsNotFound(err) {
			failures = append(
				failures,
				fmt.Errorf("detach container %s from network %s: %w", selfID, name, err),
			)
		}
	}

	_, err := cli.NetworkRemove(ctx, name, client.NetworkRemoveOptions{})
	if err != nil && !cerrdefs.IsNotFound(err) {
		failures = append(failures, fmt.Errorf("remove network %s: %w", name, err))
	}

	if err := errors.Join(failures...); err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.ledger_cluster.network_remove_failed",
			slog.String("err", err.Error()),
		)

		return err
	}

	return nil
}
