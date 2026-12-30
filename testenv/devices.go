package testenv

import (
	"context"
	"fmt"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// detachDataDiskDevices detaches every loop device attached to file, a
// path inside helper, and returns the detached device names. losetup -j
// finds the devices by the device and inode of the file.
func detachDataDiskDevices(
	ctx context.Context,
	cli *client.Client,
	helper string,
	file string,
) ([]string, error) {
	output, err := runInDataDiskHelper(ctx, cli, helper, []string{loopDeviceCommand, "-j", file})
	if err != nil {
		return nil, err
	}

	var detached []string

	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		device, _, found := strings.Cut(line, ":")
		if !found || !strings.HasPrefix(device, "/dev/loop") {
			continue
		}

		if _, err := runInDataDiskHelper(
			ctx,
			cli,
			helper,
			[]string{loopDeviceCommand, "-d", device},
		); err != nil {
			return detached, err
		}

		detached = append(detached, device)
	}

	return detached, nil
}

// removeDataDiskVolume removes one volume of the data disk.
func removeDataDiskVolume(ctx context.Context, cli *client.Client, name string) error {
	if name == "" {
		return nil
	}

	if _, err := cli.VolumeRemove(
		ctx,
		name,
		client.VolumeRemoveOptions{Force: false},
	); err != nil &&
		!cerrdefs.IsNotFound(err) {
		return dataDiskFailure(ctx, "remove volume "+name, err)
	}

	return nil
}

// runInDataDiskHelper runs command in the helper and returns its output. A
// nonzero exit is an error.
func runInDataDiskHelper(
	ctx context.Context,
	cli *client.Client,
	helper string,
	command []string,
) (string, error) {
	output, code, err := execInContainer(ctx, cli, helper, command)
	if err != nil {
		return "", err
	}

	if code != 0 {
		return "", dataDiskFailure(
			ctx,
			fmt.Sprintf("run %v in %s", command, helper),
			fmt.Errorf("%w %d: %s", errExit, code, strings.TrimSpace(output)),
		)
	}

	return output, nil
}
