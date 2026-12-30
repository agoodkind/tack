package testenv

import "errors"

var (
	errNativeRunnerAdmissionContainsTrailingData = errors.New(
		"native runner admission contains trailing data",
	)
	errNativeRunnerAdmissionDiffersFromIndependently = errors.New(
		"native runner admission differs from independently inspected daemon",
	)
	errNativeRunnerAdmissionDoesNotMatchInspectedRunner = errors.New(
		"native runner admission does not match inspected runner identity",
	)
	errNativeRunnerAdmissionDoesNotMatchItsAnonymous = errors.New(
		"native runner admission does not match its anonymous temporary volume",
	)
	errNativeRunnerAdmissionExceeds4096Bytes = errors.New(
		"native runner admission exceeds 4096 bytes",
	)
	errNativeRunnerAdmissionLacksVerifiedRawSocket = errors.New(
		"native runner admission lacks verified raw socket and equal host daemon identities",
	)
	errNativeRunnerDoesNotExecuteTheSupportedGoTest = errors.New(
		"native runner does not execute the supported Go test package",
	)
	errNativeRunnerGoCommandOrEntrypointDiffers = errors.New(
		"native runner Go command or entrypoint differs",
	)
	errNativeRunnerLoadedComposeProjectDiffers = errors.New(
		"native runner loaded Compose project differs",
	)
	errNativeRunnerMustHaveExactlyFiveWritableMounts = errors.New(
		"native runner must have exactly five writable mounts",
	)
	errNativeRunnerNameAndLabelsDiffer = errors.New(
		"native runner name and labels differ",
	)
	errNativeRunnerProjectServiceOrImmutableImageDiffers = errors.New(
		"native runner project, service or immutable image differs",
	)
	errNativeRunnerTemporaryVolumeIsNotAnonymous = errors.New(
		"native runner temporary volume is not anonymous",
	)
	errNativeRunnerWorkingDirectoryDiffersFromItsResolved = errors.New(
		"native runner working directory differs from its resolved absolute root",
	)
	errNetworkStillExists                          = errors.New("network still exists")
	errNode                                        = errors.New("node")
	errOmittedConfiguration                        = errors.New("omitted configuration")
	errPartialNetworkCreationFoundResourcesWithout = errors.New(
		"partial network creation found resources without exact ownership; preserve unknown resources",
	)
	errPartialRunnerCreationFoundResourcesWithoutExact = errors.New(
		"partial runner creation found resources without exact ownership; preserve unknown resources",
	)
	errPlannedMembers                                 = errors.New("planned members")
	errPreserve                                       = errors.New("preserve")
	errPreserveDiskHelper                             = errors.New("preserve disk helper")
	errPreserveDiskVolume                             = errors.New("preserve disk volume")
	errPreserveFixtureNetwork                         = errors.New("preserve fixture network")
	errPreserveInnerFixturesAfterEventEvidenceFailure = errors.New(
		"preserve inner fixtures after event evidence failure",
	)
	errPreserveInnerFixturesUntilTheOuterRunnerHas = errors.New(
		"preserve inner fixtures until the outer runner has stopped",
	)
	errPreserveInnerVolume           = errors.New("preserve inner volume")
	errPreserveTemporaryVolume       = errors.New("preserve temporary volume")
	errProxyAccessFileHasArchiveType = errors.New(
		"proxy access file has archive type",
	)
	errReadCgroup                                    = errors.New("read cgroup")
	errReadSearchCgroup                              = errors.New("read search cgroup")
	errReadTheCreateIndexReadinessFilesystemCounters = errors.New(
		"read the create-index readiness filesystem counters: HTTP",
	)
	errReadTheCreateIndexReadinessSettingsHTTP = errors.New(
		"read the create-index readiness settings: HTTP",
	)
	errReadTheGarbageCollectionLogOf = errors.New(
		"read the garbage collection log of",
	)
	errRefuseBaselineCacheOrUnprovenInnerVolume = errors.New(
		"refuse baseline, cache or unproven inner volume",
	)
	errRefuseBaselineOrCacheTemporaryVolume = errors.New(
		"refuse baseline or cache temporary volume",
	)
	errRefuseBaselineOrUnidentifiedDefaultNetwork = errors.New(
		"refuse baseline or unidentified default network",
	)
	errRefuseBaselineOrUnrecordedFixtureNetwork = errors.New(
		"refuse baseline or unrecorded fixture network",
	)
	errRefuseExistingGeneratedContainerName = errors.New(
		"refuse existing generated container name",
	)
	errRefuseExistingTestsServiceContainer = errors.New(
		"refuse existing tests-service container",
	)
	errRefuseUnprovenTemporaryVolume = errors.New(
		"refuse unproven temporary volume",
	)
	errRefuseUnrecordedOrBaselineInnerFixture = errors.New(
		"refuse unrecorded or baseline inner fixture",
	)
	errRefuseUnrecordedRunner = errors.New("refuse unrecorded runner")
	errRepeatsOrIsReadOnly    = errors.New("repeats or is read-only")
)
