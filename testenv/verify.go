package testenv

import (
	"fmt"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

func (execution *macRunnerExecution) owned(inspection container.InspectResponse) error {
	if !execution.baselineReady || execution.baseline.Containers[inspection.ID] ||
		inspection.ID == "" {
		return errRunnerOwnershipRequiresANonbaselineContainer
	}

	if inspection.Name != "/"+execution.name || inspection.Config == nil {
		return fixtureInputFailure(
			"owned",
			fmt.Errorf(
				"%w %s does not match generated name %s",
				errRunner,
				inspection.ID,
				execution.name,
			),
		)
	}

	for key, value := range execution.labels {
		if inspection.Config.Labels[key] != value {
			return fixtureInputFailure(
				"owned",
				fmt.Errorf(
					"%w %s does not match ownership label %s",
					errRunner,
					inspection.ID,
					key,
				),
			)
		}
	}

	return nil
}

func (execution *macRunnerExecution) verify(inspection container.InspectResponse) error {
	if err := execution.owned(inspection); err != nil {
		return err
	}

	configuration := inspection.Config
	request := execution.request()
	if inspection.Image != execution.prepared.options.Image ||
		configuration.Image != execution.prepared.options.Image {
		return errRunnerInspectionDoesNotMatchTheImmutableImage
	}

	if !slices.Equal(configuration.Entrypoint, request.Config.Entrypoint) ||
		!slices.Equal(configuration.Cmd, request.Config.Cmd) ||
		configuration.WorkingDir != request.Config.WorkingDir {
		return errRunnerInspectionDoesNotMatchTheExactGoCommand
	}

	if !macRunnerSameStopTimeout(configuration.StopTimeout, request.Config.StopTimeout) {
		return errRunnerInspectionDoesNotMatchTheConfiguredStop
	}

	actualEnvironment := slices.Clone(configuration.Env)
	slices.Sort(actualEnvironment)
	if !slices.Equal(actualEnvironment, execution.expectedEnvironment()) {
		return errRunnerInspectionDoesNotMatchPinnedImageDefaults
	}

	if inspection.NetworkSettings == nil || len(inspection.NetworkSettings.Networks) != 1 {
		return errRunnerMustAttachOnlyToTheLoadedDefaultNetwork
	}

	endpoint := inspection.NetworkSettings.Networks[execution.prepared.project.Networks["default"].Name]
	if endpoint == nil || endpoint.NetworkID != execution.networkID {
		return errRunnerDefaultNetworkIdentityDoesNotMatch
	}

	return execution.verifyMounts(inspection)
}

func (execution *macRunnerExecution) verifyMounts(inspection container.InspectResponse) error {
	if len(inspection.Mounts) != runnerMountCount {
		return errRunnerMustHaveExactlyFiveMountDestinations
	}

	seen := make(map[string]bool)
	socketRewritten := false

	for _, point := range inspection.Mounts {
		if seen[point.Destination] || !point.RW {
			return fixtureInputFailure(
				"verifyMounts",
				fmt.Errorf("runner mount %s %w", point.Destination, errMustBeUniqueAndWritable),
			)
		}

		seen[point.Destination] = true
		if point.Destination == dockerSocket && point.Type == mount.TypeBind &&
			point.Source == dockerSocket {
			socketRewritten = true

			continue
		}

		if err := execution.verifyMount(point); err != nil {
			return err
		}
	}

	if socketRewritten {
		return errMacRunnerSocketRewrite
	}

	return nil
}

func (execution *macRunnerExecution) verifyMount(point container.MountPoint) error {
	switch point.Destination {
	case execution.prepared.root:
		if point.Type == mount.TypeBind &&
			(point.Source == execution.prepared.root || point.Source == "/host_mnt"+execution.prepared.root) {
			return nil
		}
	case dockerSocket:
		if point.Type == mount.TypeBind && point.Source == rawDockerSocket {
			return nil
		}
	case buildCachePath, moduleCachePath:
		for _, volume := range execution.prepared.service.Volumes {
			if volume.Target == point.Destination && point.Type == mount.TypeVolume &&
				point.Name == volume.Source {
				return nil
			}
		}
	case runnerTemporaryPath:
		if err := execution.temporaryVolume(point); err != nil {
			return err
		}

		return nil
	}

	return fixtureInputFailure(
		"verifyMount",
		fmt.Errorf("runner mount %s %w", point.Destination, errHasUnexpectedTypeOrIdentity),
	)
}

func (execution *macRunnerExecution) temporaryVolume(point container.MountPoint) error {
	if point.Destination != runnerTemporaryPath || point.Type != mount.TypeVolume ||
		point.Name == "" {
		return errRunnerTemporaryMountMustReportAnAnonymousVolume
	}

	if execution.baseline.Volumes[point.Name] || execution.cacheVolumes[point.Name] {
		return fixtureInputFailure(
			"temporaryVolume",
			fmt.Errorf("%w %s", errRefuseBaselineOrCacheTemporaryVolume, point.Name),
		)
	}

	return nil
}

func (execution *macRunnerExecution) expectedEnvironment() []string {
	values := make(map[string]string)

	for _, value := range execution.imageEnvironment {
		name, contents, _ := strings.Cut(value, "=")
		values[name] = contents
	}

	for name, value := range execution.prepared.service.Environment {
		values[name] = *value
	}

	result := make([]string, 0, len(values))
	for name, value := range values {
		result = append(result, name+"="+value)
	}

	slices.Sort(result)

	return result
}
