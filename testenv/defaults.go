package testenv

import "errors"

const (
	maxLogLineBytes          = 1 << 20
	initialLogBuffer         = 4096
	logMatchCount            = 2
	runnerStartSeconds       = 30
	runnerTickSeconds        = 5
	conversionTimeoutMinutes = 5
	certificateHours         = 24
	nameSuffixBytes          = 4
	dockerSocket             = "/var/run/docker.sock"
	runnerTemporaryPath      = "/tmp/tack-test"
	eventIdleSeconds         = 30
	loopDeviceCommand        = "losetup"
	rawDockerSocket          = "/var/run/docker.sock.raw"
	certificateBlock         = "CERTIFICATE"
	serialBits               = 128
	usageFieldCount          = 2
	resourceTimeoutSeconds   = 20
	eventIdleConnections     = 6
	rsaKeyBits               = 2048
	percentScale             = 100
	moduleCachePath          = "/go/pkg/mod"
	testCommand              = "test"
	trueValue                = "true"
	sleepCommand             = "sleep"
	runnerMountCount         = 5
	runIDBytes               = 8
	foundationDBKind         = "foundationdb"
	backupCommand            = "fdbbackup"
	runnerSuffixBytes        = 12
	testsService             = "tests"
	passwordBytes            = 24
	searchOwnerID            = 1000
	buildCachePath           = "/root/.cache/go-build"
)

var (
	errMissingImage       = errors.New("declares no image for service")
	errCommandExit        = errors.New("exited")
	errInvisibleDirectory = errors.New("the Docker daemon cannot see")
	errDemultiplexLog     = errors.New("demultiplex the log of")
	errCopyFile           = errors.New("copy")
	errCreateBucket       = errors.New("create bucket")
	errReadProxy          = errors.New("read Traefik API")
	errDecodeService      = errors.New("decode Traefik API service")
	errMailpitStatus      = errors.New("the Mailpit server answered")
	errInspectEngine      = errors.New("inspect engine")
	errBuildProxyRequest  = errors.New("build Traefik API request")
	errBuildMailpit       = errors.New("build Mailpit request")
	errSendMailpit        = errors.New("send Mailpit request")
	errReadLog            = errors.New("read the log of")
	errWriteProbe         = errors.New("write the readiness object")
	errReadMailpit        = errors.New("read Mailpit response to")
	errProxyStatus        = errors.New("the Traefik API returned")
)
