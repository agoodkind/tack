package testenv

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/types"
)

const composeProjectNameEnv = "COMPOSE_PROJECT_NAME"

const macRunnerComposeFile = "docker-compose.test.yml"

func (prepared *macRunnerPreparation) loadCompose(ctx context.Context) error {
	return prepared.loadComposeInputs(
		ctx,
		os.Getenv(composeProjectNameEnv),
		os.Getenv(SearchClusterVariable),
	)
}

func (prepared *macRunnerPreparation) loadComposeInputs(
	ctx context.Context,
	projectName string,
	cluster string,
) error {
	path := filepath.Join(prepared.root, macRunnerComposeFile)
	contents, err := os.ReadFile(path)
	if err != nil {
		return macRunnerFailure("read test Compose file "+path, err)
	}

	if err := validateMacRunnerCompose(contents); err != nil {
		return macRunnerFailure("validate tests service in "+path, err)
	}

	environment := types.Mapping{
		"TACK_TEST_ROOT":            prepared.root,
		"TACK_SEARCH_INTEGRATION":   "1",
		"TACK_TEST_SOURCE_REVISION": "",
		SearchClusterVariable:       cluster,
	}
	project, err := loader.LoadWithContext(
		ctx,
		types.ConfigDetails{
			WorkingDir:  prepared.root,
			ConfigFiles: []types.ConfigFile{{Filename: path, Content: contents}},
			Environment: maps.Clone(environment),
		},
		func(options *loader.Options) {
			options.SetProjectName(loader.NormalizeProjectName(filepath.Base(prepared.root)), false)
			if projectName != "" {
				options.SetProjectName(projectName, true)
			}

			options.Profiles = []string{"runner"}
			options.SelectedServices = []string{testsService}
			options.SkipResolveEnvironment = true
			options.SkipResolveLabels = true
			options.SkipExtends = true
			options.SkipInclude = true
		},
	)
	if err != nil {
		return macRunnerFailure("load tests service from "+path, err)
	}

	service, present := project.Services[testsService]
	if !present {
		return fixtureFailure(
			ctx,
			"loadComposeInputs",
			fmt.Errorf("%s %w", path, errMustDefineTheTestsServiceInProfileRunner),
		)
	}

	if service.WorkingDir != prepared.root {
		return fixtureFailure(
			ctx,
			"loadComposeInputs",
			fmt.Errorf("%w %s", errTestsWorkingDirectoryMustEqualCheckoutRoot, prepared.root),
		)
	}

	if err := validateMacRunnerNestedCompose(service); err != nil {
		return err
	}

	if err := prepared.configureMacRunnerVolumes(&service, project); err != nil {
		return err
	}

	if len(service.Environment) != len(environment) || service.Environment["TMPDIR"] == nil ||
		*service.Environment["TMPDIR"] != runnerTemporaryPath {
		return errTestsEnvironmentMustDefineTMPDIRAndTheSupported
	}

	for name, value := range environment {
		if name == "TACK_TEST_ROOT" {
			continue
		}

		if service.Environment[name] == nil || *service.Environment[name] != value {
			return fixtureFailure(
				ctx,
				"loadComposeInputs",
				fmt.Errorf("%w %s", errTestsEnvironmentMustPreserveExplicit, name),
			)
		}
	}

	service.Build = nil
	service.Image = prepared.options.Image
	service.PullPolicy = "never"
	service.Entrypoint = types.ShellCommand{"/usr/local/go/bin/go"}
	service.Command = slices.Clone(prepared.command)
	prepared.project, prepared.service = project, service

	return nil
}

func (prepared *macRunnerPreparation) configureMacRunnerVolumes(
	service *types.ServiceConfig,
	project *types.Project,
) error {
	if len(service.Volumes) != runnerMountCount {
		return errTestsServiceMustDefineTheSourceSocketBuildCache
	}

	seen := make(map[string]bool)

	for index := range service.Volumes {
		volume := &service.Volumes[index]
		if seen[volume.Target] || volume.ReadOnly {
			return fixtureInputFailure(
				"configureMacRunnerVolumes",
				fmt.Errorf("tests volume %s %w", volume.Target, errMustBeUniqueAndWritable),
			)
		}

		seen[volume.Target] = true
		switch volume.Target {
		case prepared.root:
			if volume.Type != types.VolumeTypeBind || volume.Source != prepared.root {
				return errTestsSourceMustBindTheCheckoutAtItsResolved
			}
		case dockerSocket:
			if volume.Type != types.VolumeTypeBind || volume.Source != dockerSocket {
				return errTestsSocketMustBindVarRunDockerSock
			}

			volume.Source = rawDockerSocket
		case buildCachePath, moduleCachePath:
			cache, present := project.Volumes[volume.Source]
			if volume.Type != types.VolumeTypeVolume || !present || cache.Name == "" {
				return fixtureInputFailure(
					"configureMacRunnerVolumes",
					fmt.Errorf("tests cache %s %w", volume.Target, errMustUseADeclaredNamedVolume),
				)
			}

			volume.Source = cache.Name
		case runnerTemporaryPath:
			if volume.Type != types.VolumeTypeVolume || volume.Source != "" {
				return errTestsTemporaryDirectoryMustUseAnAnonymousVolume
			}
		default:
			return fixtureInputFailure(
				"configureMacRunnerVolumes",
				fmt.Errorf("%w %s", errUnsupportedTestsVolumeTarget, volume.Target),
			)
		}
	}

	return nil
}
