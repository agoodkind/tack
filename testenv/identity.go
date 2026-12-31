package testenv

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

var (
	macRunnerName        = regexp.MustCompile(`^tack-mac-runner-[0-9a-f]{24}$`)
	macRunnerContainerID = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func verifiedNativeMacRunner(
	ctx context.Context,
	docker *client.Client,
	identifier string,
	hostname string,
) (bool, error) {
	if identifier == "" {
		return false, nil
	}

	result, err := macObserve(
		ctx,
		func(observation context.Context) (client.ContainerInspectResult, error) {
			return docker.ContainerInspect(
				observation,
				identifier,
				client.ContainerInspectOptions{},
			)
		},
	)
	if err != nil {
		return false, macRunnerFailure("inspect current runner "+identifier, err)
	}

	inspection := result.Container
	if inspection.Config == nil {
		return false, errCurrentRunnerInspectionOmittedConfiguration
	}

	labels := inspection.Config.Labels
	if labels[macRunnerLabel] == "" && labels[macRunnerLabel+".native"] == "" {
		return false, nil
	}

	if err := verifyNativeMacIdentity(ctx, inspection, identifier, hostname); err != nil {
		return false, macRunnerFailure("verify marked native runner "+identifier, err)
	}

	if err := verifyNativeMacAdmission(ctx, docker, inspection); err != nil {
		return false, macRunnerFailure("verify native runner admission "+identifier, err)
	}

	return true, nil
}

func verifyNativeMacIdentity(
	ctx context.Context,
	inspection container.InspectResponse,
	identifier string,
	hostname string,
) error {
	configuration := inspection.Config
	labels := configuration.Labels
	name := strings.TrimPrefix(inspection.Name, "/")
	if !macRunnerContainerID.MatchString(identifier) || inspection.ID != identifier ||
		configuration.Hostname != hostname {
		return errCurrentHostnameAndFullRunnerIdentityDiffer
	}

	if name != labels[macRunnerLabel] || !macRunnerName.MatchString(name) ||
		labels[macRunnerLabel+".native"] != trueValue {
		return errNativeRunnerNameAndLabelsDiffer
	}

	project := labels[macRunnerProjectLabel]
	image := labels[macRunnerLabel+".image"]
	root := labels[macRunnerLabel+".root"]
	if project == "" || labels[macRunnerServiceLabel] != testsService ||
		!macRunnerImage.MatchString(image) ||
		inspection.Image != image ||
		configuration.Image != image {
		return errNativeRunnerProjectServiceOrImmutableImageDiffers
	}

	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return macRunnerFailure("resolve native runner root "+root, err)
	}

	if !filepath.IsAbs(root) || resolved != root || configuration.WorkingDir != root {
		return errNativeRunnerWorkingDirectoryDiffersFromItsResolved
	}

	return verifyNativeMacCommand(ctx, inspection, project, image, root)
}

func verifyNativeMacCommand(
	ctx context.Context,
	inspection container.InspectResponse,
	project string,
	image string,
	root string,
) error {
	configuration := inspection.Config
	command := configuration.Cmd
	prefix := serverTestCommand()
	if len(command) <= len(prefix) || !slices.Equal(command[:len(prefix)], prefix) ||
		command[len(command)-1] != "./internal/test/integration/..." {
		return errNativeRunnerDoesNotExecuteTheSupportedGoTest
	}

	validated, _, err := macRunnerArguments(command[len(prefix) : len(command)-1])
	if err != nil {
		return err
	}

	if !slices.Equal(command, validated) ||
		!slices.Equal(configuration.Entrypoint, []string{"/usr/local/go/bin/go"}) {
		return errNativeRunnerGoCommandOrEntrypointDiffers
	}

	var prepared macRunnerPreparation
	prepared.root, prepared.options.Image, prepared.command = root, image, validated
	if err := prepared.loadComposeInputs(ctx, project, ""); err != nil {
		return err
	}

	if prepared.project.Name != project {
		return errNativeRunnerLoadedComposeProjectDiffers
	}

	return verifyNativeMacMounts(inspection, &prepared)
}
