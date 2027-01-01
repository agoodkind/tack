package testenv

import "errors"

var (
	errADecoyNeedsTheImageOfTheRunnerContainerAndThis = errors.New(
		"a decoy needs the image of the runner container, and this process does not run in a container",
	)
	errAfterConsumerOwnershipChanged = errors.New(
		"after consumer ownership changed",
	)
	errAfterOwnershipChanged                        = errors.New("after ownership changed")
	errAnIsolatedRunNeedsTheNamesOfAnExistingDocker = errors.New(
		"an isolated run needs the names of an existing Docker network and its Compose project",
	)
	errAnOpenSearchClusterNeedsAtLeastOnePlannedMember = errors.New(
		"an OpenSearch cluster needs at least one planned member, not",
	)
	errAppearedAfterBaseline               = errors.New("appeared after baseline")
	errAsynchronousOpenTofuCommandPanicked = errors.New(
		"asynchronous OpenTofu command panicked",
	)
	errCannotProveTemporaryVolumeIdentityAndAbsence = errors.New(
		"cannot prove temporary-volume identity and absence for missing or refused runner",
	)
	errCompletedDockerWaitReceiverDidNotProvideIts = errors.New(
		"completed Docker wait receiver did not provide its outcome",
	)
	errContainer                          = errors.New("container")
	errContainerEventEvidenceExceeds16MiB = errors.New(
		"container event evidence exceeds 16 MiB",
	)
	errContainerEventMessagesClosedUnexpectedly = errors.New(
		"container event messages closed unexpectedly",
	)
	errContainerEventObserverPanic = errors.New(
		"container event observer panic",
	)
	errContainerEventObserverStoppedDuringRuntime = errors.New(
		"container event observer stopped during runtime",
	)
	errContainerEventStreamClosedUnexpectedly = errors.New(
		"container event stream closed unexpectedly",
	)
	errContainerStillExists                       = errors.New("container still exists")
	errContainerWaitDidNotProvideAResponseOrError = errors.New(
		"container wait did not provide a response or error",
	)
	errContainerWaitReceiverPanic = errors.New(
		"container wait receiver panic",
	)
	errCPUStat                                    = errors.New("cpu.stat of")
	errCurrentHostnameAndFullRunnerIdentityDiffer = errors.New(
		"current hostname and full runner identity differ",
	)
	errCurrentRunnerInspectionOmittedConfiguration = errors.New(
		"current runner inspection omitted configuration",
	)
	errDidNotReportState           = errors.New("did not report state")
	errDisappearedDuringInvocation = errors.New(
		"disappeared during invocation",
	)
	errDockerEventStreamExceeds32MiB = errors.New(
		"docker event stream exceeds 32 MiB",
	)
	errDuplicateGoTestFlag                        = errors.New("duplicate Go test flag -")
	errEngine                                     = errors.New("engine")
	errEvidenceDirectoryMustNotContainTheCheckout = errors.New(
		"evidence directory must not contain the checkout",
	)
	errExit                                     = errors.New("exit")
	errFinalLogsRequireAnInspectedStoppedRunner = errors.New(
		"final logs require an inspected stopped runner",
	)
	errFixture                             = errors.New("fixture")
	errFixtureCreationEvidenceExceeds16MiB = errors.New(
		"fixture creation evidence exceeds 16 MiB",
	)
	errFixtureEventInspectionsExceed4096 = errors.New(
		"fixture event inspections exceed 4096",
	)
	errFixtureLogAttributionRequiresCompleteFinalDocker = errors.New(
		"fixture log attribution requires complete final Docker logs",
	)
	errFoundationDBWasNotAvailableBeforeTheDeadline = errors.New(
		"FoundationDB was not available before the deadline; last status",
	)
	errHasUnexpectedTypeOrIdentity = errors.New(
		"has unexpected type or identity",
	)
	errHostAdmissionRequiresInspectedRawSocketAndEqual = errors.New(
		"host admission requires inspected raw socket and equal daemon identities",
	)
	errInventoryIsIncompleteOrExceeds = errors.New(
		"inventory is incomplete or exceeds",
	)
	errIsNeitherAnEngineOfThisTestProcessNorItsRunner = errors.New(
		"is neither an engine of this test process nor its runner",
	)
	errIsNotARegularFile                         = errors.New("is not a regular file")
	errIsolateRunHasAlreadyConfiguredThisProcess = errors.New(
		"IsolateRun has already configured this process",
	)
	errIsolateRunMustRunBeforeThisProcessStartsAnEngine = errors.New(
		"IsolateRun must run before this process starts an engine or network",
	)
	errLacksTheTestenvIdentities = errors.New(
		"lacks the testenv identities",
	)
	errLacksVerifiedAbsence                           = errors.New("lacks verified absence")
	errLocalDockerDaemonDidNotReportItsIDArchitecture = errors.New(
		"local Docker daemon did not report its ID, architecture and version",
	)
	errLocalImageID                                  = errors.New("local image ID")
	errLocalInspectionAndRawSocketsIdentifyDifferent = errors.New(
		"local inspection and raw sockets identify different Docker daemons",
	)
	errMarkedNativeRunner                     = errors.New("marked native runner")
	errMember                                 = errors.New("member")
	errMultipleComposeDocumentsAreUnsupported = errors.New(
		"multiple Compose documents are unsupported",
	)
	errMultipleContainersMatchPartialRunnerOwnership = errors.New(
		"multiple containers match partial runner ownership; preserve unknown containers",
	)
	errMultipleDefaultNetworksMatch = errors.New(
		"multiple default networks match",
	)
	errMultipleNetworksMatchPartialDefaultNetworkOwnership = errors.New(
		"multiple networks match partial default-network ownership; preserve unknown networks",
	)
	errMustBeUniqueAndWritable = errors.New(
		"must be unique and writable",
	)
	errMustContainGoTests                       = errors.New("must contain Go tests")
	errMustDefineTheTestsServiceInProfileRunner = errors.New(
		"must define the tests service in profile runner",
	)
	errMustIdentifyTheGitRepositoryRoot = errors.New(
		"must identify the Git repository root",
	)
	errMustUseADeclaredNamedVolume = errors.New(
		"must use a declared named volume",
	)
	errMustUseModuleGoodkindIoTack = errors.New(
		"must use module goodkind.io/tack/integration",
	)
	errNativeGitScopeReaderOmittedRawIgnoreConfiguration = errors.New(
		"native Git scope reader omitted raw ignore configuration",
	)
)
