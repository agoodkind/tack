package testenv

import (
	"context"
	"log/slog"
	"os"
	"strconv"

	"goodkind.io/tack/core/clock"
)

func executeMacRunner(
	ctx context.Context,
	caller context.Context,
	prepared *macRunnerPreparation,
	preparationError error,
) (MacTestResult, error) {
	var state macRunnerExecution
	execution := &state
	execution.prepared = prepared
	execution.name = prepared.name
	execution.baseline = macRunnerBaseline{
		Containers: make(map[string]bool),
		Networks:   make(map[string]bool),
		Volumes:    make(map[string]bool),
	}
	execution.preserved = macRunnerBaseline{
		Containers: make(map[string]bool),
		Networks:   make(map[string]bool),
		Volumes:    make(map[string]bool),
	}
	execution.anonymousVolumes, execution.cacheVolumes = make(map[string]bool), make(
		map[string]bool,
	)
	execution.projectContainers = make(map[string]bool)
	execution.temporaryVolumes = make(map[string]macRunnerTemporaryVolume)
	execution.fixtures = newMacRunnerFixtures()
	execution.startedAt = clock.Now().UTC()
	execution.write("wrapper.pid", strconv.Itoa(os.Getpid())+"\n")
	primary := execution.stage("source preparation", preparationError)
	if primary == nil {
		primary = execution.prepareExecution(ctx)
	}

	if primary == nil {
		primary = execution.stage("runner runtime", execution.run(ctx))
	}

	err := execution.finalize(ctx, primary)
	if err != nil {
		slog.ErrorContext(caller, "testenv.run_mac.failed", slog.String("err", err.Error()))
	}

	return execution.result(caller, err)
}

func (execution *macRunnerExecution) prepareExecution(ctx context.Context) error {
	execution.labels = map[string]string{
		macRunnerLabel:             execution.name,
		macRunnerLabel + ".native": trueValue,
		macRunnerLabel + ".image":  execution.prepared.options.Image,
		macRunnerLabel + ".root":   execution.prepared.root,
		macRunnerProjectLabel:      execution.prepared.project.Name,
		macRunnerServiceLabel:      testsService,
	}
	if err := execution.stage("daemon and image inspection", execution.connect(ctx)); err != nil {
		return err
	}

	if err := execution.stage("baseline snapshot", execution.snapshot(ctx)); err != nil {
		return err
	}

	if err := execution.stage(
		"event subscription",
		execution.observeEvents(context.WithoutCancel(ctx)),
	); err != nil {
		return err
	}

	if err := execution.stage("default network", execution.prepareNetwork(ctx)); err != nil {
		return err
	}

	return execution.stage("runner creation", execution.create(ctx))
}
