package testenv

import (
	"context"
	"fmt"
	"maps"

	"github.com/containerd/errdefs"
)

func (execution *macRunnerExecution) cleanupDiskHelper(
	ctx context.Context,
	identifier string,
) error {
	helper := execution.fixtures.Containers[identifier]
	imageName, dataName := helper.Name+"-image", helper.Name+"-data"
	if err := execution.inventoryDiskHelper(ctx, identifier); err != nil {
		return err
	}

	for _, name := range []string{imageName, dataName} {
		if proven, candidate := execution.fixtures.Volumes[name]; candidate && !proven {
			return fixtureFailure(
				ctx,
				"cleanupDiskHelper",
				fmt.Errorf(
					"%w %s with unproven volume %s",
					errPreserveDiskHelper,
					identifier,
					name,
				),
			)
		}
	}

	for _, name := range []string{imageName, dataName} {
		if _, proven := execution.fixtures.NamedVolumes[name]; !proven {
			continue
		}

		if err := execution.fixtureVolumeConsumers(ctx, name, name == dataName); err != nil {
			return err
		}
	}

	if execution.fixtures.Volumes[dataName] {
		if err := execution.removeVolume(ctx, dataName); err != nil {
			return err
		}
	}

	inspection, err := execution.inspect(ctx, identifier)
	if errdefs.IsNotFound(err) {
		return nil
	}

	if err != nil {
		return err
	}

	if inspection.Config == nil || !maps.Equal(inspection.Config.Labels, helper.Labels) {
		return fixtureFailure(
			ctx,
			"cleanupDiskHelper",
			fmt.Errorf("preserve disk helper %s %w", identifier, errAfterOwnershipChanged),
		)
	}

	_, err = execution.inspectVolume(ctx, dataName)
	if !errdefs.IsNotFound(err) {
		return macRunnerAbsence("disk volume", dataName, err)
	}

	if _, err := detachDataDiskDevices(
		ctx,
		execution.defaultClient,
		helper.Name,
		dataDiskMount+"/"+dataDiskFileName,
	); err != nil {
		return err
	}

	return execution.removeFixture(ctx, identifier)
}

func macRunnerSameFixtureOwner(left, right map[string]string) bool {
	for _, key := range []string{managedLabel, runnerLabel, hostLabel, processLabel, runLabel} {
		if left[key] == "" || left[key] != right[key] {
			return false
		}
	}

	return true
}

func (execution *macRunnerExecution) verifyDiskVolume(ctx context.Context, name string) error {
	recorded, named := execution.fixtures.NamedVolumes[name]
	if !named {
		return nil
	}

	inspection, err := execution.inspectVolume(ctx, name)
	if errdefs.IsNotFound(err) {
		return nil
	}

	if err != nil {
		return macRunnerFailure("inspect disk volume "+name, err)
	}

	if inspection.Volume.Name != recorded.Name || inspection.Volume.Driver != recorded.Driver ||
		!maps.Equal(inspection.Volume.Labels, recorded.Labels) ||
		!maps.Equal(inspection.Volume.Options, recorded.Options) ||
		inspection.Volume.CreatedAt != recorded.CreatedAt {
		return fixtureFailure(
			ctx,
			"verifyDiskVolume",
			fmt.Errorf("preserve disk volume %s %w", name, errAfterOwnershipChanged),
		)
	}

	return nil
}
