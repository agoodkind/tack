package testenv

import "errors"

var (
	errTestsWorkingDirectoryMustEqualCheckoutRoot = errors.New(
		"tests working directory must equal checkout root",
	)
	errTheCreateIndexReadinessFilesystemRequestDid = errors.New(
		"the create-index readiness filesystem request did not return a response",
	)
	errTheCreateIndexReadinessSettingsRequestDidNot = errors.New(
		"the create-index readiness settings request did not return a response",
	)
	errTheDockerVMDiskHas                         = errors.New("the Docker VM disk has")
	errTheFilesystemResponseDidNotIncludeAnyNodes = errors.New(
		"the filesystem response did not include any nodes",
	)
	errTheFoundationDBClusterReported = errors.New(
		"the FoundationDB cluster reported",
	)
	errTheMailpitServerStores                         = errors.New("the Mailpit server stores")
	errTheReadinessResponseOmittedClusterBlocksCreate = errors.New(
		"the readiness response omitted cluster.blocks.create_index",
	)
	errTheSyntheticFixturePasswordIsEmpty = errors.New(
		"the synthetic fixture password is empty",
	)
	errTheTestProcessDoesNotRunInAContainerAndOpenTofu = errors.New(
		"the test process does not run in a container, and OpenTofu commands run in the runner container",
	)
	errUnsupportedGitExcludesFilePath = errors.New(
		"unsupported Git excludesFile path",
	)
	errUnsupportedGoTestArgument    = errors.New("unsupported Go test argument")
	errUnsupportedTests             = errors.New("unsupported tests")
	errUnsupportedTestsBuildField   = errors.New("unsupported tests build field")
	errUnsupportedTestsServiceField = errors.New(
		"unsupported tests service field",
	)
	errUnsupportedTestsVolumeFieldBindCreateHostPath = errors.New(
		"unsupported tests volume field bind.create_host_path",
	)
	errUnsupportedTestsVolumeTarget = errors.New(
		"unsupported tests volume target",
	)
	errVMustEnableVerboseOutput       = errors.New("-v must enable verbose output")
	errVolumeStillExists              = errors.New("volume still exists")
	errWaitRunner                     = errors.New("wait runner")
	errWasNotCreatedByThisTestProcess = errors.New(
		"was not created by this test process",
	)
	errWithCurrentEndpointsOrChangedOwnership = errors.New(
		"with current endpoints or changed ownership",
	)
	errWithoutExactOwnership                       = errors.New("without exact ownership")
	errWithoutExactOwnershipOrWithCurrentEndpoints = errors.New(
		"without exact ownership or with current endpoints",
	)
	errWithoutItsImageMount = errors.New("without its image mount")
)
