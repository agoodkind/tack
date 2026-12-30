package testenv

import (
	"context"
	"strconv"
	"time"

	"github.com/moby/moby/client"
)

func (execution *macRunnerExecution) finalize(ctx context.Context, primary error) error {
	cleanupContext, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		2*time.Minute+execution.prepared.stopGrace(),
	)
	defer cancel()
	var failures []error
	if execution.acceptedID != "" {
		inspection, err := execution.inspect(cleanupContext, execution.acceptedID)
		if err == nil {
			err = execution.stopRunner(cleanupContext, inspection)
		}

		failures = append(failures, execution.stage("runner stop", err))
		terminal, terminalErr := execution.inspect(cleanupContext, execution.acceptedID)
		if terminalErr == nil {
			execution.terminal = &terminal
			writeMacRunnerJSON(execution, "outer-terminal.json", terminal)
		}

		failures = append(failures, execution.stage("terminal inspection", terminalErr))
	}

	failures = append(failures, execution.finishAttach())
	failures = append(failures, execution.finishWait(cleanupContext))
	if execution.acceptedID != "" {
		logErr := execution.captureFinalLogs(cleanupContext)
		execution.status("final-logs.exit", logErr)
		failures = append(failures, execution.stage("final log retrieval", logErr))
	}

	failures = append(failures, execution.finishEvents())
	var attributionErr, fixtureCleanupErr error
	if execution.defaultClient != nil && execution.baselineReady {
		attributionErr = execution.stage(
			"fixture attribution",
			execution.attributeFixtures(cleanupContext),
		)
		if execution.observerError != nil {
			fixtureCleanupErr = execution.stage(
				"fixture cleanup",
				errPreserveInnerFixturesAfterEventEvidenceFailure,
			)
		} else {
			fixtureCleanupErr = execution.stage(
				"fixture cleanup",
				execution.cleanupFixtures(cleanupContext),
			)
		}

		cleanupErr := execution.cleanup(cleanupContext)
		execution.status("cleanup.exit", cleanupErr)
		failures = append(failures, execution.stage("outer cleanup", cleanupErr))
	}

	failures = append(
		failures,
		execution.finalizeFixtureEvidence(cleanupContext, attributionErr, fixtureCleanupErr),
	)
	sourceErr := execution.prepared.verifySources()
	if !execution.prepared.sourceCaptured {
		sourceErr = errSourceCaptureDidNotCompleteSourceVerification
	}

	execution.status("source-hash-verification.exit", sourceErr)

	failures = append(failures, execution.stage("source verification", sourceErr))
	for _, docker := range []*client.Client{
		execution.defaultClient,
		execution.rawClient,
		execution.eventClient,
	} {
		if docker != nil {
			failures = append(failures, docker.Close())
		}
	}

	if execution.eventTransport != nil {
		execution.eventTransport.CloseIdleConnections()
	}

	primaryCode := 1
	if primary == nil && execution.runtimeExit != nil {
		primaryCode = *execution.runtimeExit
	}

	execution.write("primary.exit", strconv.Itoa(primaryCode)+"\n")

	return macRunnerErrors(
		"finalize invocation",
		primary,
		macRunnerErrors("finalize stages", failures...),
		macRunnerErrors("finalize evidence", execution.evidenceErrors...),
	)
}
