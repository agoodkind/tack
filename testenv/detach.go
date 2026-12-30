package testenv

import (
	"context"
	"fmt"
	"maps"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

func (execution *macRunnerExecution) removeFixtureNetwork(
	ctx context.Context,
	identifier string,
) error {
	fixture, recorded := execution.fixtures.Networks[identifier]
	if !recorded || execution.baseline.Networks[identifier] || identifier == execution.networkID {
		return fixtureFailure(
			ctx,
			"removeFixtureNetwork",
			fmt.Errorf("%w %s", errRefuseBaselineOrUnrecordedFixtureNetwork, identifier),
		)
	}

	inspection, err := execution.inspectNetwork(ctx, identifier)
	if errdefs.IsNotFound(err) {
		fixture.Absent = true
		execution.fixtures.Networks[identifier] = fixture

		return nil
	}

	if err != nil {
		return macRunnerFailure("inspect fixture network "+identifier, err)
	}

	current := inspection.Network
	if current.ID != identifier || current.Name != fixture.Name ||
		!execution.fixtureOwner(current.Labels) ||
		!maps.Equal(current.Labels, fixture.Labels) {
		return fixtureFailure(
			ctx,
			"removeFixtureNetwork",
			fmt.Errorf("%w %s after ownership changed", errPreserveFixtureNetwork, identifier),
		)
	}

	if _, attached := current.Containers[execution.acceptedID]; attached {
		if err := execution.disconnectRunner(ctx, identifier); err != nil {
			return err
		}
	}

	inspection, err = execution.inspectNetwork(ctx, identifier)
	if err != nil {
		return err
	}

	if len(inspection.Network.Containers) != 0 ||
		!execution.fixtureOwner(inspection.Network.Labels) {
		return fixtureFailure(
			ctx,
			"removeFixtureNetwork",
			fmt.Errorf(
				"preserve fixture network %s %w",
				identifier,
				errWithCurrentEndpointsOrChangedOwnership,
			),
		)
	}

	_, err = macObserve(
		ctx,
		func(observation context.Context) (client.NetworkRemoveResult, error) {
			return execution.defaultClient.NetworkRemove(
				observation,
				identifier,
				client.NetworkRemoveOptions{},
			)
		},
	)
	execution.operation("fixture network remove", identifier, err)
	if err != nil {
		return macRunnerFailure("remove fixture network "+identifier, err)
	}

	_, err = execution.inspectNetwork(ctx, identifier)
	if !errdefs.IsNotFound(err) {
		return macRunnerAbsence("fixture network", identifier, err)
	}

	fixture.Absent = true
	execution.fixtures.Networks[identifier] = fixture

	return nil
}

func (execution *macRunnerExecution) disconnectRunner(
	ctx context.Context,
	identifier string,
) error {
	outer, err := execution.inspect(ctx, execution.acceptedID)
	if err != nil {
		return err
	}

	if err := execution.owned(outer); err != nil {
		return err
	}

	if outer.State == nil || outer.State.Running {
		return fixtureFailure(
			ctx,
			"removeFixtureNetwork",
			fmt.Errorf("%w %s while outer runner runs", errPreserveFixtureNetwork, identifier),
		)
	}

	_, err = macObserve(
		ctx,
		func(observation context.Context) (client.NetworkDisconnectResult, error) {
			return execution.defaultClient.NetworkDisconnect(
				observation,
				identifier,
				client.NetworkDisconnectOptions{Container: execution.acceptedID},
			)
		},
	)
	execution.operation("fixture network disconnect", identifier, err)
	if err != nil {
		return macRunnerFailure("detach stopped runner from fixture network "+identifier, err)
	}

	return nil
}
