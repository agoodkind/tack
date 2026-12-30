package testenv

import (
	"fmt"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

func verifyNativeMacMounts(
	inspection container.InspectResponse,
	prepared *macRunnerPreparation,
) error {
	var execution macRunnerExecution
	execution.prepared = prepared
	execution.cacheVolumes = make(map[string]bool)

	for _, volume := range prepared.service.Volumes {
		if volume.Target == buildCachePath || volume.Target == moduleCachePath {
			execution.cacheVolumes[volume.Source] = true
		}
	}

	if len(inspection.Mounts) != runnerMountCount {
		return errNativeRunnerMustHaveExactlyFiveWritableMounts
	}

	seen := make(map[string]bool)

	for _, point := range inspection.Mounts {
		if seen[point.Destination] || !point.RW {
			return fixtureInputFailure(
				"verifyNativeMacMounts",
				fmt.Errorf("native runner mount %s %w", point.Destination, errRepeatsOrIsReadOnly),
			)
		}

		seen[point.Destination] = true
		if point.Destination == runnerTemporaryPath {
			if point.Type != mount.TypeVolume || !macRunnerAnonymousMount(inspection, point) ||
				execution.cacheVolumes[point.Name] {
				return errNativeRunnerTemporaryVolumeIsNotAnonymous
			}

			continue
		}

		if point.Destination == dockerSocket && point.Type == mount.TypeBind &&
			point.Source == dockerSocket {
			continue
		}

		if err := execution.verifyMount(point); err != nil {
			return macRunnerFailure(
				fmt.Sprintf(
					"native runner inspected mount source=%q target=%q type=%q",
					point.Source,
					point.Destination,
					point.Type,
				),
				err,
			)
		}
	}

	return nil
}
