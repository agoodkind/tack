package ops

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"goodkind.io/tack/core/config"
)

const retentionFDBClusterFile = "/etc/foundationdb/fdb.cluster"

type retentionDeleteError struct {
	cause     error
	requested int
	uncertain bool
}

func (err *retentionDeleteError) Error() string { return err.cause.Error() }
func (err *retentionDeleteError) Unwrap() error { return err.cause }

// retentionFDBOperation is one fdbbackup operation that retention runs.
type retentionFDBOperation string

const (
	retentionFDBStatus   retentionFDBOperation = "status"
	retentionFDBDescribe retentionFDBOperation = "describe"
	retentionFDBExpire   retentionFDBOperation = "expire"
	retentionFDBDelete   retentionFDBOperation = "delete"
)

// retentionFDBUsesSourceCluster maps each fdbbackup operation to whether it
// connects to the source cluster. fdbbackup delete reads only the backup
// container and does not accept a cluster file.
var retentionFDBUsesSourceCluster = map[retentionFDBOperation]bool{
	retentionFDBStatus:   true,
	retentionFDBDescribe: true,
	retentionFDBExpire:   true,
	retentionFDBDelete:   false,
}

func revalidateRetentionFDB(
	ctx context.Context,
	cfg *config.Config,
	cutoff time.Time,
	action retentionFDBAction,
) error {
	actions, err := planRetentionFDB(ctx, cfg, cutoff)
	if err != nil {
		return err
	}

	selected := false

	for _, current := range actions {
		if current.Name == action.Name && current.Action == action.Action {
			selected = true
		}
	}

	if !selected {
		return &opsError{
			message: fmt.Sprintf(
				"FoundationDB retention action %s for %s no longer satisfies selection guards",
				action.Action,
				action.Name,
			),
		}
	}

	return nil
}

func applyRetentionFDB(
	ctx context.Context,
	cfg *config.Config,
	cutoff time.Time,
	action retentionFDBAction,
) error {
	destination, err := fdbBlobstoreURL(cfg, action.Name)
	if err != nil {
		return err
	}

	arguments := []string{"-d", destination}
	switch action.Action {
	case retentionFDBExpire:
		timestamp, err := fdbRestoreTimestampArg(cutoff.UTC())
		if err != nil {
			return err
		}

		arguments = append(
			arguments,
			"--expire-before-version",
			strconv.FormatInt(action.ExpireBeforeVersion, 10),
			"--restorable-after-timestamp",
			timestamp,
		)
	case retentionFDBDelete:
	case retentionFDBStatus, retentionFDBDescribe:
		return &opsError{
			message: fmt.Sprintf(
				"FoundationDB operation %q does not remove backup data",
				action.Action,
			),
		}
	default:
		return &opsError{
			message: fmt.Sprintf("unsupported FoundationDB retention action %q", action.Action),
		}
	}

	_, err = retentionFDBCommand(ctx, cfg, action.Action, arguments...)
	if err != nil {
		return &retentionDeleteError{cause: err, requested: 0, uncertain: true}
	}

	return nil
}
