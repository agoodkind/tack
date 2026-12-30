package testenv

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
)

func (execution *macRunnerExecution) finishAttach() error {
	var failures []error
	if execution.attach != nil {
		if execution.started {
			err := macRunnerAwait(execution.attachDone, "attached runtime output")
			failures = append(failures, err)
			if !errors.Is(err, errMacRunnerStreamTimeout) {
				execution.attachDone = nil
			}
		}

		execution.attach.Close()
	}

	if execution.attachCancel != nil {
		execution.attachCancel()
	}

	if execution.attachDone != nil {
		failures = append(
			failures,
			macRunnerAwait(execution.attachDone, "attached runtime output after close"),
		)
		execution.attachDone = nil
	}

	if execution.logFile != nil {
		failures = append(failures, execution.logFile.Close())
		path := filepath.Join(execution.prepared.options.EvidenceDirectory, "attach.log")
		slog.Debug(
			"testenv.run_mac.attach_preserve",
			slog.String("runner", execution.acceptedID),
			slog.String("artifact", path),
		)
		if err := os.Rename(execution.logFile.Name(), path); err != nil {
			failures = append(failures, macRunnerFailure("preserve attached runtime output", err))
		}
	}

	if execution.attach == nil {
		return macRunnerErrors("close runtime output", failures...)
	}

	err := macRunnerErrors("complete runtime output", failures...)
	execution.status("attach.exit", err)

	return execution.stage("attach completion", err)
}

func (execution *macRunnerExecution) finishEvents() error {
	var failures []error
	if execution.eventCancel != nil {
		execution.eventCancel()
	}

	if execution.eventDone != nil {
		execution.observerError = macRunnerErrors(
			"complete event observer",
			execution.observerError,
			macRunnerAwait(execution.eventDone, "container event observer"),
		)
		failures = append(failures, execution.stage("event completion", execution.observerError))
		execution.eventDone = nil
	}

	for _, file := range []*os.File{execution.eventsFile, execution.eventsErrorFile} {
		if file != nil {
			failures = append(failures, file.Close())
		}
	}

	return macRunnerErrors("complete event evidence", failures...)
}

func (execution *macRunnerExecution) result(ctx context.Context, err error) (MacTestResult, error) {
	code := 1
	if err == nil && execution.runtimeExit != nil {
		code = *execution.runtimeExit
	}

	interrupted := errors.Is(ctx.Err(), context.Canceled)
	if interrupted {
		code = 130
	}

	evidenceErr := execution.summarize(code, interrupted, err)
	if evidenceErr != nil {
		err = macRunnerErrors("final evidence", err, evidenceErr)
		if !interrupted {
			code = 1
		}

		execution.write("wrapper.exit", strconv.Itoa(code)+"\n")
	}

	return MacTestResult{
		ExitCode:          code,
		EvidenceDirectory: execution.prepared.options.EvidenceDirectory,
		RunnerID:          execution.runnerID(),
	}, err
}
