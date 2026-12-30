package testenv

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const (
	macRunnerAdmissionPath    = "/tmp/tack-test/mac-runner-admission.json"
	macRunnerAdmissionVersion = 1
	macRunnerAdmissionLimit   = 4096
)

type macRunnerAdmission struct {
	Version         int    `json:"version"`
	RunnerID        string `json:"runner_id"`
	Name            string `json:"name"`
	Image           string `json:"image"`
	Root            string `json:"root"`
	Project         string `json:"project"`
	TemporaryVolume string `json:"temporary_volume"`
	HostDaemonID    string `json:"host_daemon_id"`
	RawDaemonID     string `json:"raw_daemon_id"`
	Architecture    string `json:"architecture"`
	DaemonVersion   string `json:"daemon_version"`
	RawSocketSource string `json:"raw_socket_source"`
}

func (execution *macRunnerExecution) admitRunner(
	ctx context.Context,
	inspection container.InspectResponse,
) error {
	if err := execution.verify(inspection); err != nil {
		return err
	}

	receipt := macRunnerAdmission{
		Version:         macRunnerAdmissionVersion,
		RunnerID:        inspection.ID,
		Name:            execution.name,
		Image:           inspection.Image,
		Root:            execution.prepared.root,
		Project:         execution.prepared.project.Name,
		TemporaryVolume: execution.temporaryVolumes[inspection.ID].Name,
		HostDaemonID:    execution.hostDaemon.ID,
		RawDaemonID:     execution.rawDaemon.ID,
		Architecture:    execution.hostDaemon.Architecture,
		DaemonVersion:   execution.hostDaemon.Version,
		RawSocketSource: "",
	}
	for _, point := range inspection.Mounts {
		if point.Destination == dockerSocket {
			receipt.RawSocketSource = point.Source
		}
	}

	if receipt.RawSocketSource != rawDockerSocket || receipt.HostDaemonID == "" ||
		receipt.HostDaemonID != receipt.RawDaemonID {
		return errHostAdmissionRequiresInspectedRawSocketAndEqual
	}

	contents, err := json.Marshal(receipt)
	if err != nil {
		return macRunnerFailure("encode runner admission", err)
	}

	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	if err := writer.WriteHeader(&tar.Header{
		Typeflag: tar.TypeReg,
		Name:     "mac-runner-admission.json",
		Mode:     0o600,
		Size:     int64(len(contents)),
	}); err != nil {
		return macRunnerFailure("archive runner admission", err)
	}

	if _, err := writer.Write(contents); err != nil {
		return macRunnerFailure("write runner admission archive", err)
	}

	if err := writer.Close(); err != nil {
		return macRunnerFailure("close runner admission archive", err)
	}

	observation, cancel := context.WithTimeout(ctx, macRunnerObservation)
	defer cancel()
	_, err = execution.rawClient.CopyToContainer(
		observation,
		inspection.ID,
		client.CopyToContainerOptions{DestinationPath: runnerTemporaryPath, Content: &archive},
	)
	execution.operation("runner admission write", inspection.ID, err)
	if err != nil {
		return macRunnerFailure("write admitted runner receipt "+inspection.ID, err)
	}

	writeMacRunnerJSON(execution, "host-admission.json", receipt)

	return nil
}
