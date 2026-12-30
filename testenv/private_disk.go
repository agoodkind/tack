package testenv

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

const (
	// openSearchDataPath is the engine's data path in the image.
	openSearchDataPath = "/usr/share/opensearch/data"
	// openSearchMLDiskThreshold is the least free disk space at which ML
	// Commons still loads and runs the search model. Configs sets the same
	// value on every Tack search member.
	openSearchMLDiskThreshold = openSearchFreeSpaceKey + "=" + openSearchFreeSpaceFloor
	// openSearchInfoInterval is the minimum cluster.info.update.interval of
	// OpenSearch 3.8.0. The disk threshold monitor reads disk use at that
	// interval.
	openSearchInfoInterval = "cluster.info.update.interval=10s"
)

// openSearchEngineSettings are the container settings of one engine. With
// an empty dataVolume the data path stays on the container's own
// filesystem. The image entrypoint passes each nodeSettings entry to
// OpenSearch as an -E setting.
type openSearchEngineSettings struct {
	memoryBytes            int64
	dataVolume             string
	nodeSettings           []string
	securityDirectory      string
	securityLogin          *openSearchSecurityLogin
	administratorDirectory string
}

// openSearchHostConfig shares holder's network stack and applies the
// memory limit and the optional data volume.
func openSearchHostConfig(holder string, settings openSearchEngineSettings) *container.HostConfig {
	hostConfig := &container.HostConfig{
		NetworkMode: container.NetworkMode("container:" + holder),
		Memory:      settings.memoryBytes,
	}
	if settings.dataVolume != "" {
		hostConfig.Mounts = []mount.Mount{
			{Type: mount.TypeVolume, Source: settings.dataVolume, Target: openSearchDataPath},
		}
	}

	return hostConfig
}

// DisposableOpenSearchOptions sizes one disposable engine. DataBytes is
// the size of the ext4 filesystem mounted at the data path.
type DisposableOpenSearchOptions struct {
	MemoryBytes int64
	DataBytes   int64
	// SharedDiskPolicy applies the shared engine's disk settings when true.
	// When false, the engine uses the default percentage watermarks.
	SharedDiskPolicy bool
}

// DisposableEngine is one engine that belongs to one test. Its data path
// is a filesystem of fixed size on the disk of the Docker VM, and the disk
// threshold monitor reads that filesystem. A test fills it to cross the
// flood-stage watermark without filling the Docker VM disk or a shared
// engine.
type DisposableEngine struct {
	Fixture OpenSearchFixture
}

// DisposableOpenSearch starts an engine that no other test shares on a
// data disk of DataBytes, and requires the container's cgroup memory limit
// to equal MemoryBytes. It first removes any data disk that an earlier
// killed run left behind. The test's cleanup removes the engine, the
// address holder, and the data disk when the test passes, fails, or stops
// during the start. Like a cluster, the engine starts only when
// [SearchClusterVariable] is "1".
//
// The test can change disk usage independently of other fixtures.
//
//	MemoryBytes: 8589934592
func DisposableOpenSearch(t *testing.T, options DisposableOpenSearchOptions) *DisposableEngine {
	t.Helper()
	skipWhenShort(t)
	skipWithoutSearchCluster(t)
	ctx, cancel := context.WithTimeout(t.Context(), provisionTimeout)
	defer cancel()
	var fixture OpenSearchFixture
	var created []string
	var disk openSearchDataDisk
	t.Cleanup(func() { removeDisposableOpenSearch(t, fixture.Container, created, disk) })
	cli, err := dockerClient(ctx)
	if err != nil {
		t.Fatalf("open docker client: %v", err)
	}

	defer func() { _ = cli.Close() }()
	removed, err := removeLeftoverDataDisks(ctx, cli)
	if len(removed) > 0 {
		t.Logf("removed data disks left by an earlier killed run: %s", strings.Join(removed, ", "))
	}

	if err != nil {
		t.Fatalf("remove data disks left by an earlier killed run: %v", err)
	}

	disk, err = createOpenSearchDataDisk(ctx, cli, options.DataBytes)
	if err != nil {
		t.Fatalf("create the disposable OpenSearch data disk: %v", err)
	}

	nodeSettings := []string{openSearchInfoInterval, openSearchMLDiskThreshold}
	if options.SharedDiskPolicy {
		nodeSettings = append([]string{openSearchInfoInterval}, openSearchFreeSpaceSettings()...)
	}

	fixture, created, err = provisionOpenSearch(
		ctx,
		openSearchEngineSettings{
			memoryBytes:  options.MemoryBytes,
			dataVolume:   disk.dataVolume,
			nodeSettings: nodeSettings,

			securityDirectory:      "",
			securityLogin:          nil,
			administratorDirectory: "",
		},
	)
	if err != nil {
		t.Fatalf("start disposable OpenSearch: %v", err)
	}

	engine := &DisposableEngine{Fixture: fixture}
	limit := strings.TrimSpace(engine.run(t, "cat", "/sys/fs/cgroup/memory.max"))
	if limit != strconv.FormatInt(options.MemoryBytes, 10) {
		t.Fatalf(
			"OpenSearch %s cgroup memory.max = %s, want %d",
			fixture.Container,
			limit,
			options.MemoryBytes,
		)
	}

	return engine
}
