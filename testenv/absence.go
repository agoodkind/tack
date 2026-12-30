package testenv

import (
	"context"

	"github.com/containerd/errdefs"
)

func (execution *macRunnerExecution) finalizeFixtureEvidence(
	ctx context.Context,
	attribution error,
	cleanup error,
) error {
	finalAttribution := execution.attributeFixtures(ctx)
	attribution = macRunnerErrors(
		"verify final attribution",
		attribution,
		finalAttribution,
		execution.observerError,
	)
	execution.attributionComplete = execution.acceptedID != "" && attribution == nil
	var failures []error

	for identifier, fixture := range execution.fixtures.Containers {
		_, err := execution.inspect(ctx, identifier)
		if !errdefs.IsNotFound(err) {
			failures = append(failures, macRunnerAbsence("final inner container", identifier, err))

			continue
		}

		fixture.Absent = true
		execution.fixtures.Containers[identifier] = fixture
	}

	for identifier, fixture := range execution.fixtures.Networks {
		_, err := execution.inspectNetwork(ctx, identifier)
		if !errdefs.IsNotFound(err) {
			failures = append(failures, macRunnerAbsence("final inner network", identifier, err))

			continue
		}

		fixture.Absent = true
		execution.fixtures.Networks[identifier] = fixture
	}

	for name, proven := range execution.fixtures.Volumes {
		if !proven {
			continue
		}

		_, err := execution.inspectVolume(ctx, name)
		if !errdefs.IsNotFound(err) {
			failures = append(failures, macRunnerAbsence("final inner volume", name, err))
		}
	}

	cleanup = macRunnerErrors(
		"verify final fixture cleanup",
		cleanup,
		macRunnerErrors("final fixture inventory", failures...),
	)
	execution.fixtureCleanupComplete = execution.attributionComplete && cleanup == nil
	execution.status("fixture-attribution.exit", attribution)
	execution.status("fixture-cleanup.exit", cleanup)
	writeMacRunnerJSON(execution, "fixture-ids.json", execution.fixtures)
	writeMacRunnerJSON(execution, "inner-process-ids.json", execution.fixtures.Processes)
	writeMacRunnerJSON(execution, "unattributed-preserved-ids.json", execution.fixtures.Preserved)

	return macRunnerErrors("finalize fixture evidence", attribution, cleanup)
}

func macRunnerAbsence(kind, id string, err error) error {
	if err == nil {
		err = errResourceStillExists
	}

	return macRunnerFailure("verify "+kind+" "+id+" absence", err)
}
