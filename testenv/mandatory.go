package testenv

import "errors"

var (
	errRequireANewAbsoluteEvidenceDirectory = errors.New(
		"require a new absolute evidence directory",
	)
	errRequireANonemptyValueFor = errors.New(
		"require a nonempty value for -",
	)
	errRequireAPositiveCount                = errors.New("require a positive -count")
	errRequireAPositiveGoDurationForTimeout = errors.New(
		"require a positive Go duration for -timeout",
	)
	errRequireATestsService          = errors.New("require a tests service")
	errRequireAValueFor              = errors.New("require a value for -")
	errRequireAnAbsoluteCheckoutRoot = errors.New(
		"require an absolute checkout root",
	)
	errRequireAnAbsoluteHOMEForLocalDockerDesktopSockets = errors.New(
		"require an absolute HOME for local Docker Desktop sockets",
	)
	errRequireAnImmutableLocalImageIDSha256Followed = errors.New(
		"require an immutable local image ID: sha256 followed by 64 lowercase hexadecimal digits",
	)
	errRequireExistingProjectCacheVolume = errors.New(
		"require existing project cache volume",
	)
	errRequireOneNonemptyRunExpression = errors.New(
		"require one nonempty -run expression",
	)
	errRequiredExternalDefaultNetwork = errors.New(
		"required external default network",
	)
	errResourceStillExists                   = errors.New("resource still exists")
	errRunMacRequiresLocalMacOSDockerDesktop = errors.New(
		"run-mac requires local macOS Docker Desktop",
	)
	errRunner                                         = errors.New("runner")
	errRunnerCreationDidNotProduceAnAcceptedContainer = errors.New(
		"runner creation did not produce an accepted container",
	)
	errRunnerDefaultNetworkIdentityDoesNotMatch = errors.New(
		"runner default network identity does not match",
	)
	errRunnerFinalInspectionDoesNotAgreeWithContainerWait = errors.New(
		"runner final inspection does not agree with ContainerWait status",
	)
	errRunnerInspectionDidNotReportItsTemporaryVolume = errors.New(
		"runner inspection did not report its temporary volume; preserve runner",
	)
	errRunnerInspectionDoesNotMatchPinnedImageDefaults = errors.New(
		"runner inspection does not match pinned-image defaults and prepared environment overrides",
	)
	errRunnerInspectionDoesNotMatchTheConfiguredStop = errors.New(
		"runner inspection does not match the configured stop grace period",
	)
	errRunnerInspectionDoesNotMatchTheExactGoCommand = errors.New(
		"runner inspection does not match the exact Go command, entrypoint and working directory",
	)
	errRunnerInspectionDoesNotMatchTheImmutableImage = errors.New(
		"runner inspection does not match the immutable image ID",
	)
	errRunnerInspectionRepeatsTheTemporaryMount = errors.New(
		"runner inspection repeats the temporary mount",
	)
	errRunnerMustAttachOnlyToTheLoadedDefaultNetwork = errors.New(
		"runner must attach only to the loaded default network",
	)
	errRunnerMustHaveExactlyFiveMountDestinations = errors.New(
		"runner must have exactly five mount destinations",
	)
	errRunnerOwnershipRequiresANonbaselineContainer = errors.New(
		"runner ownership requires a nonbaseline container ID",
	)
	errRunnerRemainedCreatedFor30SecondsAfterStartup = errors.New(
		"runner remained Created for 30 seconds after startup",
	)
	errRunnerStateObservationDidNotReportState = errors.New(
		"runner state observation did not report state",
	)
	errRunnerTemporaryMountLacksAnonymousVolumeProof = errors.New(
		"runner temporary mount lacks anonymous volume proof",
	)
	errRunnerTemporaryMountMustReportAnAnonymousVolume = errors.New(
		"runner temporary mount must report an anonymous volume identity",
	)
	errRunsInThisContainerAndADecoyNeedsAProcessThat = errors.New(
		"runs in this container, and a decoy needs a process that has exited",
	)
	errRuntimeOutputObserverPanic = errors.New(
		"runtime output observer panic",
	)
	errSnapshotContains             = errors.New("snapshot contains")
	errSnapshotHasNoCompletedStatus = errors.New(
		"snapshot has no completed status",
	)
	errSourceCaptureDidNotCompleteSourceVerification = errors.New(
		"source capture did not complete; source verification remains unavailable",
	)
	errSourceHashChanged            = errors.New("source hash changed")
	errSourcePathEscapesGitCheckout = errors.New(
		"source path escapes Git checkout",
	)
	errSourceReaderRequiresNativeGitFilesystemStorage = errors.New(
		"source reader requires native Git filesystem storage",
	)
	errSymbolicLinks                                   = errors.New("symbolic links")
	errTestsEnvironmentMustDefineTMPDIRAndTheSupported = errors.New(
		"tests environment must define TMPDIR and the supported test inputs",
	)
	errTestsEnvironmentMustPreserveExplicit = errors.New(
		"tests environment must preserve explicit",
	)
	errTestsServiceMustDefineTheSourceSocketBuildCache = errors.New(
		"tests service must define the source, socket, build cache, module cache and temporary volume",
	)
	errTestsServiceMustUseOnlyTheLoadedProjectSDefault = errors.New(
		"tests service must use only the loaded project's default network",
	)
	errTestsSocketMustBindVarRunDockerSock = errors.New(
		"tests socket must bind /var/run/docker.sock",
	)
	errTestsSourceMustBindTheCheckoutAtItsResolved = errors.New(
		"tests source must bind the checkout at its resolved root",
	)
	errTestsTemporaryDirectoryMustUseAnAnonymousVolume = errors.New(
		"tests temporary directory must use an anonymous volume",
	)
)
