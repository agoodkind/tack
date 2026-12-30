package testenv

import (
	"strings"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/volume"
)

func (execution *macRunnerExecution) attributeDiskVolumes(creates []macRunnerObservedCreate) {
	for _, observed := range creates {
		if observed.Volume == nil {
			if observed.Event.Type == events.VolumeEventType && observed.Error != "" {
				execution.preserveFailedDiskCreate(observed)
			}

			continue
		}

		volume := *observed.Volume
		if execution.baseline.Volumes[volume.Name] || execution.cacheVolumes[volume.Name] ||
			!execution.fixtureOwner(volume.Labels) {
			continue
		}

		if !strings.HasPrefix(volume.Name, dataDiskPrefix+volume.Labels[processLabel]+"-") ||
			(!strings.HasSuffix(
				volume.Name,
				"-image",
			) && !strings.HasSuffix(volume.Name, "-data")) {
			continue
		}

		if _, recorded := execution.fixtures.Volumes[volume.Name]; !recorded {
			execution.fixtures.Volumes[volume.Name] = false
			execution.preserveFixture(
				"volume",
				volume.Name,
				"disk creation lacks matching helper ownership",
				true,
			)
		}

		for _, fixture := range execution.fixtures.Containers {
			if !macRunnerSameFixtureOwner(volume.Labels, fixture.Labels) {
				continue
			}

			if macRunnerDiskVolume(fixture, volume) {
				execution.fixtures.Volumes[volume.Name] = true
				execution.fixtures.NamedVolumes[volume.Name] = volume
				delete(execution.fixtures.Preserved, "volume:"+volume.Name)
			}
		}
	}
}

func (execution *macRunnerExecution) preserveFailedDiskCreate(observed macRunnerObservedCreate) {
	name := observed.Event.Actor.ID
	if execution.baseline.Volumes[name] || execution.cacheVolumes[name] ||
		execution.fixtures.Volumes[name] {
		return
	}

	for _, helper := range execution.fixtures.Containers {
		if !strings.HasPrefix(helper.Name, dataDiskPrefix) ||
			(name != helper.Name+"-image" && name != helper.Name+"-data") {
			continue
		}

		for _, point := range helper.Volumes {
			if point.Name == helper.Name+"-image" && point.Target == dataDiskMount {
				execution.fixtures.Volumes[name] = false
				execution.preserveFixture(
					"volume",
					name,
					"disk create inspection failed: "+observed.Error,
					true,
				)
			}
		}
	}
}

func macRunnerDiskVolume(helper macRunnerFixture, diskVolume volume.Volume) bool {
	if !strings.HasPrefix(helper.Name, dataDiskPrefix) || diskVolume.Driver != "local" {
		return false
	}

	for _, point := range helper.Volumes {
		if point.Name != helper.Name+"-image" || point.Target != dataDiskMount {
			continue
		}

		if diskVolume.Name == point.Name {
			return true
		}

		return diskVolume.Name == helper.Name+"-data" && diskVolume.Options["type"] == "ext4" &&
			strings.HasPrefix(diskVolume.Options["device"], "/dev/loop")
	}

	return false
}

func (execution *macRunnerExecution) diskHelper(fixture macRunnerFixture) bool {
	return strings.HasPrefix(fixture.Name, dataDiskPrefix)
}
