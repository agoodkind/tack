package testenv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func verifyNativeMacAdmission(
	ctx context.Context,
	docker *client.Client,
	inspection container.InspectResponse,
) error {
	file, err := os.Open(macRunnerAdmissionPath)
	if err != nil {
		return macRunnerFailure("open required native runner admission", err)
	}

	contents, readErr := io.ReadAll(io.LimitReader(file, macRunnerAdmissionLimit+1))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return macRunnerFailure("read native runner admission", err)
	}

	if len(contents) > macRunnerAdmissionLimit {
		return errNativeRunnerAdmissionExceeds4096Bytes
	}

	var receipt macRunnerAdmission
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&receipt); err != nil {
		return macRunnerFailure("decode native runner admission", err)
	}

	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return errNativeRunnerAdmissionContainsTrailingData
	}

	labels := inspection.Config.Labels
	if receipt.Version != macRunnerAdmissionVersion || receipt.RunnerID != inspection.ID ||
		receipt.Name != strings.TrimPrefix(inspection.Name, "/") ||
		receipt.Image != inspection.Image ||
		receipt.Root != labels[macRunnerLabel+".root"] ||
		receipt.Project != labels[macRunnerProjectLabel] {
		return errNativeRunnerAdmissionDoesNotMatchInspectedRunner
	}

	if receipt.RawSocketSource != rawDockerSocket || receipt.HostDaemonID == "" ||
		receipt.HostDaemonID != receipt.RawDaemonID {
		return errNativeRunnerAdmissionLacksVerifiedRawSocket
	}

	matchedVolume := false

	for _, point := range inspection.Mounts {
		if point.Destination == runnerTemporaryPath && point.Name == receipt.TemporaryVolume &&
			macRunnerAnonymousMount(inspection, point) {
			matchedVolume = true
		}
	}

	if !matchedVolume {
		return errNativeRunnerAdmissionDoesNotMatchItsAnonymous
	}

	info, err := macObserve(
		ctx,
		func(observation context.Context) (client.SystemInfoResult, error) {
			return docker.Info(observation, client.InfoOptions{})
		},
	)
	if err != nil {
		return macRunnerFailure("inspect admitted runner daemon", err)
	}

	version, err := macObserve(
		ctx,
		func(observation context.Context) (client.ServerVersionResult, error) {
			return docker.ServerVersion(observation, client.ServerVersionOptions{})
		},
	)
	if err != nil {
		return macRunnerFailure("inspect admitted runner daemon version", err)
	}

	if info.Info.ID != receipt.HostDaemonID || version.Arch != receipt.Architecture ||
		version.Version != receipt.DaemonVersion {
		return fixtureFailure(
			ctx,
			"verifyNativeMacAdmission",
			fmt.Errorf("%w %s", errNativeRunnerAdmissionDiffersFromIndependently, info.Info.ID),
		)
	}

	return nil
}
