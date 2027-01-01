package ops

import (
	"slices"
	"testing"

	"github.com/moby/moby/api/types/container"
	"goodkind.io/tack/core/config"
)

func TestSeedContainer(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{
		DeployImageTag:   "release",
		BackupFDBNetwork: "qa",
		OpsFDBClusterDir: "/cluster",
	}
	mounts := []container.MountPoint{
		{Source: "/private", Destination: "/run/secrets/OTHER"},
		{Source: "/login", Destination: "/run/secrets/DATABASE_URL"},
	}
	options, err := seedOptions(cfg, mounts)
	if err != nil {
		t.Fatal(err)
	}

	if options.Image != "ghcr.io/agoodkind/tack-ops:release" || options.Network != "qa" ||
		!options.PrivateOutput || !slices.Equal(
		options.Cmd,
		[]string{"seed", "--execute", "--operator-service", "tack-provision"},
	) ||
		!slices.Equal(
			options.Binds,
			[]string{"/login:/run/secrets/DATABASE_URL:ro", "/cluster:/etc/foundationdb"},
		) {
		t.Fatalf("unexpected seed container: %+v", options)
	}

	if _, err := seedOptions(cfg, mounts[:1]); err == nil {
		t.Fatal("seed accepted a missing database login")
	}
}
