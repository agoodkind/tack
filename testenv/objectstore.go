package testenv

import (
	"fmt"
)

const (
	// objectStoreImage matches the production SeaweedFS release. The configs
	// repository runs SeaweedFS in a separate guest and pins
	// seaweedfs_version in ansible/inventory/group_vars/seaweedfs_all.yml.
	// Update this tag with it.
	objectStoreImage = "chrislusf/seaweedfs:4.45"
	// objectStorePort is the engine's S3 port.
	objectStorePort = "8333"
	// objectStoreConfigPath specifies the S3 identity file that production
	// passes as -s3.config.
	objectStoreConfigPath = "/etc/seaweedfs/s3.json"
	// objectStoreRegion specifies the region for request signatures.
	// SeaweedFS accepts any region, but signatures require one.
	objectStoreRegion = "us-east-1"
	// objectStoreWriterName and objectStoreReaderName identify the two
	// identities.
	objectStoreWriterName = "tack-testenv"
	objectStoreReaderName = "tack-testenv-read-only"
	// objectStoreVolumeCount is the engine's volume count.
	objectStoreVolumeCount = "512"
	// objectStoreHolderSeconds exceeds the lifetime of a test binary.
	objectStoreHolderSeconds = "2147483647"
	// objectStoreKeyBytes is the random size of each generated key.
	objectStoreKeyBytes = 16
)

// objectStoreCommand runs production's weed invocation with the image's
// data directory and test-specific volume allocation and restart settings.
// Each test creates a bucket with its own collection and volumes. The
// fixed volume limit permits these allocations without depending on runner
// disk size. SeaweedFS does not preallocate the volumes. Disabling
// master.resumeState speeds leader election after restart and preserves
// buckets and objects.
var objectStoreCommand = []string{
	"server",
	"-dir=/data",
	"-s3",
	"-s3.config=" + objectStoreConfigPath,
	"-ip.bind=::",
	"-master.volumeSizeLimitMB=1024",
	"-volume.max=" + objectStoreVolumeCount,
	"-master.resumeState=false",
}

// objectStoreEnv allocates one volume per new collection instead of seven.
var objectStoreEnv = []string{"WEED_MASTER_VOLUME_GROWTH_COPY_1=1"}

// ObjectStoreBucket specifies a test bucket and its connection
// credentials.
type ObjectStoreBucket struct {
	// Endpoint is the engine's S3 URL. Requests must use path-style
	// addressing, as they must against production's SeaweedFS.
	Endpoint string
	Region   string
	Bucket   string
	// AccessKey and SecretKey sign as the identity that may read and write
	// every bucket.
	AccessKey string
	SecretKey string
	// ReadOnlyAccessKey and ReadOnlySecretKey sign read and list requests.
	// The engine rejects writes from this identity with AccessDenied.
	ReadOnlyAccessKey string
	ReadOnlySecretKey string
	// Container identifies the engine for [StopObjectStore] and
	// [StartObjectStore].
	Container string
}

// objectStoreConfig is the S3 identity file the engine reads.
type objectStoreConfig struct {
	Identities []objectStoreIdentity `json:"identities"`
}

// objectStoreIdentity is one identity of the S3 identity file.
type objectStoreIdentity struct {
	Name        string                  `json:"name"`
	Credentials []objectStoreCredential `json:"credentials"`
	Actions     []string                `json:"actions"`
}

// objectStoreCredential is one key pair of an identity.
type objectStoreCredential struct {
	AccessKey string `json:"accessKey"`
	SecretKey string `json:"secretKey"`
}

var objectStoreState provisioned

// ObjectStore returns a new empty bucket on this process's SeaweedFS
// engine. Each call creates a separate bucket to isolate the test's
// objects.
//
// Use the bucket for test objects.
//
//	Object key: reports/day-1
func ObjectStore(testCase T) ObjectStoreBucket {
	testCase.Helper()
	skipWhenShort(testCase)
	containerName := objectStoreState.get(testCase, provisionObjectStore)
	bucket, err := newObjectStoreBucket(testCase.Context(), containerName)
	if err != nil {
		_, _ = fmt.Fprintf(testCase.Output(), "testenv: %v\n", err)
		testCase.FailNow()
	}

	return bucket
}
