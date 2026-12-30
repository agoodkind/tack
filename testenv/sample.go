package testenv

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/moby/client"
)

// parseCPUStat reads usage_usec, throttled_usec, and nr_throttled from a
// cgroup v2 cpu.stat file.
func parseCPUStat(name, contents string) (ContainerCPUSample, error) {
	values := map[string]int64{}

	for line := range strings.SplitSeq(contents, "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), " ")
		if !found {
			continue
		}

		number, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			continue
		}

		values[key] = number
	}

	for _, key := range []string{"usage_usec", "throttled_usec", "nr_throttled"} {
		if _, found := values[key]; !found {
			failure := fmt.Errorf("%w %s has no %s: %q", errCPUStat, name, key, contents)
			slog.Error(
				"testenv.operation_failed",
				slog.String("operation", "parseCPUStat"),
				slog.Any("err", errors.Unwrap(failure)),
			)

			return ContainerCPUSample{
					Container:        name,
					UsageMicros:      0,
					ThrottledMicros:  0,
					ThrottledPeriods: 0,
				},
				failure
		}
	}

	return ContainerCPUSample{
		Container:        name,
		UsageMicros:      values["usage_usec"],
		ThrottledMicros:  values["throttled_usec"],
		ThrottledPeriods: values["nr_throttled"],
	}, nil
}

// readCgroupFile reads one file of a container's cgroup v2 directory.
func readCgroupFile(ctx context.Context, cli *client.Client, name, file string) (string, error) {
	contents, exitCode, err := execInContainer(
		ctx,
		cli,
		name,
		[]string{"cat", "/sys/fs/cgroup/" + file},
	)
	if err != nil {
		return "", err
	}

	if exitCode != 0 {
		err := fmt.Errorf(
			"%w %s of %s: exit %d: %s",
			errReadCgroup,
			file,
			name,
			exitCode,
			strings.TrimSpace(contents),
		)
		slog.ErrorContext(
			ctx,
			"testenv.resources.cgroup_failed",
			slog.String("container", name),
			slog.String("err", err.Error()),
		)

		return "", err
	}

	return strings.TrimSpace(contents), nil
}

// requireEvidenceContainer accepts an engine this process started or the
// container this process runs in, and rejects every other container.
func requireEvidenceContainer(ctx context.Context, cli *client.Client, name string) error {
	owned.Lock()
	isOwned := slices.Contains(owned.containers, name)
	owned.Unlock()
	if isOwned {
		return nil
	}

	runner, err := selfContainer(ctx, cli)
	if err != nil {
		return err
	}

	if runner != "" && runner == name {
		return nil
	}

	err = fmt.Errorf("container %s %w", name, errIsNeitherAnEngineOfThisTestProcessNorItsRunner)
	slog.ErrorContext(ctx, "testenv.resources.unowned", slog.String("err", err.Error()))

	return err
}
