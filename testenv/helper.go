package testenv

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

// startDataDiskHelper starts a privileged helper container named name with
// mounts, and records it for Release. losetup creates the loop device node
// in the /dev of the Docker VM. A privileged container gets its own copy
// of /dev. The helper binds the VM /dev to see the new node.
func startDataDiskHelper(
	ctx context.Context,
	cli *client.Client,
	name string,
	mounts []mount.Mount,
) error {
	if err := ensureImage(
		ctx,
		cli,
		engineSpec{
			kind:          dataDiskKind,
			image:         dataDiskImage,
			platform:      nil,
			cmd:           nil,
			env:           nil,
			files:         nil,
			entrypoint:    nil,
			networkOf:     "",
			name:          "",
			healthcheck:   nil,
			attachNetwork: "",
			ipv4Address:   netip.Addr{},
			extraHosts:    nil,
			privileged:    false,
			tmpfs:         nil,
		},
	); err != nil {
		return err
	}

	owner, err := prepareCreate(ctx, cli)
	if err != nil {
		return err
	}

	_, err = cli.ContainerCreate(
		ctx,
		client.ContainerCreateOptions{
			Config: &container.Config{
				Image:      dataDiskImage,
				Entrypoint: []string{sleepCommand},
				Cmd:        []string{openSearchHolderSeconds},
				Labels:     ownerLabels(owner),
			},
			HostConfig: &container.HostConfig{
				Privileged:  true,
				NetworkMode: "none",
				Mounts: append(
					mounts,
					mount.Mount{Type: mount.TypeBind, Source: "/dev", Target: "/dev"},
				),
			},
			Name: name,
		},
	)
	if err != nil {
		return dataDiskFailure(ctx, "create the disk helper "+name, err)
	}

	own(name)
	if _, err := cli.ContainerStart(ctx, name, client.ContainerStartOptions{}); err != nil {
		return dataDiskFailure(ctx, "start the disk helper "+name, err)
	}

	return nil
}

// requireDataDiskSpace reads the free space of the Docker VM disk through
// the image volume of helper. The fill writes nearly the whole data disk.
// requireDataDiskSpace returns an error when the free space is less than
// sizeBytes plus dataDiskMarginBytes.
func requireDataDiskSpace(
	ctx context.Context,
	cli *client.Client,
	helper string,
	sizeBytes int64,
) error {
	output, err := runInDataDiskHelper(
		ctx,
		cli,
		helper,
		[]string{"df", "-B1", "--output=avail", dataDiskMount},
	)
	if err != nil {
		return err
	}

	lines := strings.Split(strings.TrimSpace(output), "\n")
	free, err := strconv.ParseInt(strings.TrimSpace(lines[len(lines)-1]), 10, 64)
	if err != nil {
		return dataDiskFailure(
			ctx,
			"read the free space of the Docker VM disk from "+strconv.Quote(output),
			err,
		)
	}

	needed := sizeBytes + dataDiskMarginBytes
	if free < needed {
		return dataDiskFailure(
			ctx,
			"check the Docker VM disk before the data disk",
			fmt.Errorf(
				"%w %d bytes free; the %d byte data disk plus an %d byte margin needs %d bytes",
				errTheDockerVMDiskHas,
				free,
				sizeBytes,
				dataDiskMarginBytes,
				needed,
			),
		)
	}

	return nil
}
