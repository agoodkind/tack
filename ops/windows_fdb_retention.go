package ops

import (
	"context"
	"fmt"
	"time"

	"goodkind.io/tack/core/config"
)

type retentionFDBAction struct {
	Name                string                `json:"name"`
	Action              retentionFDBOperation `json:"action"`
	Window              fdbRestorableVersions `json:"window"`
	ExpireBeforeVersion int64                 `json:"expire_before_version,omitempty"`
}

func planRetentionFDB(
	ctx context.Context,
	cfg *config.Config,
	cutoff time.Time,
) ([]retentionFDBAction, error) {
	if _, err := fdbRestoreTimestampArg(cutoff.UTC()); err != nil {
		return nil, err
	}

	markers, err := listImmediateObjects(
		ctx,
		newBackupS3Client(cfg),
		cfg.BackupS3BucketMain,
		fdbBackupMarkerPrefix,
	)
	if err != nil {
		return nil, err
	}

	if len(markers) == 0 {
		return nil, nil
	}

	cutoffVersion, err := retentionFDBCutoffVersion(ctx, cfg, cutoff)
	if err != nil {
		return nil, err
	}

	activeName, err := readRetentionFDBActiveName(ctx, cfg)
	if err != nil {
		return nil, err
	}

	names := fdbBackupNames(markers)
	windows, err := retentionFDBWindows(ctx, cfg, names, activeName)
	if err != nil {
		return nil, err
	}

	return selectRetentionActions(ctx, cfg, cutoff, cutoffVersion, activeName, names, windows)
}

func selectRetentionActions(
	ctx context.Context,
	cfg *config.Config,
	cutoff time.Time,
	cutoffVersion int64,
	activeName string,
	names []string,
	windows map[string]fdbRestorableVersions,
) ([]retentionFDBAction, error) {
	actions := make([]retentionFDBAction, 0, len(names))

	for _, name := range names {
		window := windows[name]
		if window.MinVersion >= cutoffVersion {
			continue
		}

		if window.MaxVersion >= cutoffVersion {
			version, err := retentionFDBExpireVersion(ctx, cfg, name, cutoff)
			if err != nil {
				return nil, err
			}

			actions = append(
				actions,
				retentionFDBAction{
					Name:                name,
					Action:              retentionFDBExpire,
					Window:              window,
					ExpireBeforeVersion: version,
				},
			)

			continue
		}

		if name == activeName {
			return nil, &opsError{
				message: fmt.Sprintf(
					"active FoundationDB backup %s does not establish restorability at cutoff %s",
					name,
					formatFDBTime(cutoff),
				),
			}
		}

		survives, err := retentionFDBHasSurvivor(ctx, cfg, name, cutoff, cutoffVersion, windows)
		if err != nil {
			return nil, err
		}

		if !survives {
			return nil, &opsError{
				message: fmt.Sprintf(
					"expired FoundationDB backup %s does not have a verified newer retained survivor",
					name,
				),
			}
		}

		actions = append(
			actions,
			retentionFDBAction{
				Name:                name,
				Action:              retentionFDBDelete,
				Window:              window,
				ExpireBeforeVersion: 0,
			},
		)
	}

	return actions, nil
}
