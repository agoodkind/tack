package testenv

import (
	"errors"
	"log/slog"
	"strconv"
)

func (execution *macRunnerExecution) summarize(code int, interrupted bool, err error) error {
	if execution.runtimeExit != nil {
		execution.write("runtime.exit", strconv.Itoa(*execution.runtimeExit)+"\n")
	}

	execution.write("wrapper.exit", strconv.Itoa(code)+"\n")
	if err != nil {
		execution.write("wrapper.error", err.Error()+"\n")
	}

	if artifactErr := macRunnerErrors(
		"write result artifacts",
		execution.evidenceErrors...,
	); artifactErr != nil {
		err = macRunnerErrors("record final result", err, artifactErr)
		if !interrupted {
			code = 1
		}

		execution.write("wrapper.exit", strconv.Itoa(code)+"\n")
	}

	summary := macRunnerSummary{
		Name:                   execution.name,
		RunnerID:               execution.runnerID(),
		RuntimeExit:            execution.runtimeExit,
		ExitCode:               code,
		Interrupted:            interrupted,
		Started:                execution.started,
		AttachComplete:         false,
		FinalLogsComplete:      false,
		EventsComplete:         false,
		Error:                  "",
		Stages:                 execution.stages,
		CreatedIDs:             execution.createdIDs,
		AnonymousVolumes:       execution.anonymousVolumes,
		Preserved:              execution.preserved,
		Baseline:               execution.baseline,
		RemovedElsewhere:       execution.removedElsewhere,
		TemporaryVolumes:       execution.temporaryVolumes,
		Wait:                   execution.waitEvidence,
		Operations:             execution.operations,
		CleanupComplete:        false,
		UnknownResources:       execution.unknownResources,
		Caches:                 execution.cacheVolumes,
		NetworkID:              execution.networkID,
		NetworkCreated:         execution.networkCreated,
		InnerAttribution:       "incomplete",
		Fixtures:               execution.fixtures,
		AttributionComplete:    execution.attributionComplete,
		FixtureCleanupComplete: execution.fixtureCleanupComplete,
		FullCleanupComplete:    false,
	}
	for _, stage := range execution.stages {
		if stage.Name == "outer cleanup" && stage.Error == "" {
			summary.CleanupComplete = true
		}

		if stage.Name == "attach completion" && stage.Error == "" {
			summary.AttachComplete = true
		}

		if stage.Name == "final log retrieval" && stage.Error == "" {
			summary.FinalLogsComplete = true
		}

		if stage.Name == "event completion" && stage.Error == "" {
			summary.EventsComplete = true
		}
	}

	summary.CleanupComplete = summary.CleanupComplete && summary.EventsComplete &&
		len(summary.UnknownResources) == 0
	if summary.AttributionComplete {
		summary.InnerAttribution = "verified"
	}

	if execution.waitOutcome != nil {
		summary.CleanupComplete = summary.CleanupComplete && execution.waitEvidence != nil &&
			execution.waitEvidence.ReceiverComplete
	}

	if err != nil {
		summary.Error = err.Error()
	}

	summary.FullCleanupComplete = summary.CleanupComplete && summary.FixtureCleanupComplete
	writeMacRunnerJSON(execution, "result.json", summary)

	return macRunnerErrors("write final evidence", execution.evidenceErrors...)
}

func (execution *macRunnerExecution) runnerID() string {
	if execution.acceptedID != "" {
		return execution.acceptedID
	}

	if len(execution.createdIDs) != 0 {
		return execution.createdIDs[len(execution.createdIDs)-1]
	}

	return ""
}

func macRunnerErrors(operation string, failures ...error) error {
	err := errors.Join(failures...)
	if err != nil {
		slog.Error(
			"testenv.run_mac.failed",
			slog.String("operation", operation),
			slog.String("err", err.Error()),
		)
	}

	return err
}
