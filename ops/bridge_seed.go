package ops

import (
	"github.com/moby/moby/api/types/container"
	"goodkind.io/tack/core/config"
)

const seedDatabaseFile = "/run/secrets/DATABASE_URL"

func seedImage(cfg *config.Config) string {
	return "ghcr.io/agoodkind/tack-ops:" + cfg.DeployImageTag
}

// Seed needs a database login and FoundationDB cluster files. Keep other
// application secrets out of this container.
func seedOptions(cfg *config.Config, mounts []container.MountPoint) (runOneShotOptions, error) {
	for _, mount := range mounts {
		if mount.Destination != seedDatabaseFile || mount.Source == "" {
			continue
		}

		return runOneShotOptions{
			Image:      seedImage(cfg),
			Network:    cfg.BackupFDBNetwork,
			Entrypoint: nil,
			Name:       "",
			Cmd: []string{
				seedCommand,
				"--execute",
				"--operator-service",
				"tack-provision",
			},
			Env: []string{
				"ENV=" + cfg.Env,
				"SEED_EMAIL=" + cfg.SeedEmail,
				"SEED_NAME=" + cfg.SeedName,
				"DATABASE_URL_FILE=" + seedDatabaseFile,
				"FDB_CLUSTER_FILE=" + storeClusterFile,
				"FDB_TRANSACTION_TIMEOUT=" + cfg.FDBTransactionTimeout.String(),
				"OPENSEARCH_ENDPOINT=" + cfg.SearchEndpoint,
			},
			Binds: []string{
				mount.Source + ":" + seedDatabaseFile + ":ro",
				cfg.OpsFDBClusterDir + ":" + storeClusterMountPath,
			},
			ExtraHosts:    nil,
			PrivateOutput: true,
		}, nil
	}

	return runOneShotOptions{}, &opsError{
		message: "provision seed: mount " + seedDatabaseFile + " on " + cfg.OpsAppContainer,
	}
}
