package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
)

var errIntegrityManifestEmpty = errors.New("manifest does not contain any entries")

// repairIDPattern accepts repair IDs with 1 to 128 characters.
// The first character must be an ASCII letter or digit.
// Each later character must be an ASCII letter, digit, period, underscore,
// colon, or hyphen.
var repairIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func nodeIntegrityManifestDigest(
	ctx context.Context,
	manifest NodeIntegrityManifest,
) (string, error) {
	manifest.Digest = ""
	encoded, err := json.Marshal(manifest)
	if err != nil {
		wrapped := fmt.Errorf("encode node integrity manifest: %w", err)
		slog.ErrorContext(ctx, "repair.manifest.encode_failed", slog.String("err", wrapped.Error()))

		return "", wrapped
	}

	sum := sha256.Sum256(encoded)

	return hex.EncodeToString(sum[:]), nil
}

func checkNodeIntegrityRequest(request NodeIntegrityRequest) error {
	if err := checkManifestHeader(
		request.Version,
		request.Ticket,
		len(request.Entries),
	); err != nil {
		return err
	}

	for index := range request.Entries {
		if request.Entries[index].Source != nil {
			return &opsError{
				message: fmt.Sprintf(
					"request entry %s has source evidence; the freeze sets it",
					request.Entries[index].RepairID,
				),
			}
		}
	}

	return checkEntries(request.Entries)
}

func checkNodeIntegrityManifest(ctx context.Context, manifest NodeIntegrityManifest) error {
	if err := checkManifestHeader(
		manifest.Version,
		manifest.Ticket,
		len(manifest.Entries),
	); err != nil {
		return err
	}

	digest, err := nodeIntegrityManifestDigest(ctx, manifest)
	if err != nil {
		return err
	}

	if manifest.Digest != digest {
		return &opsError{
			message: fmt.Sprintf(
				"manifest digest %q does not match its content digest %q",
				manifest.Digest,
				digest,
			),
		}
	}

	for index := range manifest.Entries {
		if err := checkFrozenSource(ctx, manifest.Entries[index]); err != nil {
			return err
		}
	}

	return checkEntries(manifest.Entries)
}

func checkManifestHeader(version int, ticket string, entries int) error {
	if version != nodeIntegrityManifestVersion {
		wrapped := fmt.Errorf(
			"manifest version %d is not %d; "+
				"convert parent instructions to result.parent_id and freeze the request again: %w",
			version,
			nodeIntegrityManifestVersion,
			domain.ErrInvalidArgument,
		)
		slog.Error("repair.manifest.version_failed", slog.String("err", wrapped.Error()))

		return wrapped
	}

	if ticket != nodeIntegrityTicket {
		return &opsError{
			message: fmt.Sprintf("manifest ticket %q is not %s", ticket, nodeIntegrityTicket),
		}
	}

	if entries == 0 {
		return errIntegrityManifestEmpty
	}

	return nil
}

func checkEntries(entries []NodeIntegrityEntry) error {
	repairIDs := make(map[string]bool, len(entries))

	nodeIDs := make(map[uuid.UUID]bool, len(entries))
	for index := range entries {
		entry := entries[index]
		if !repairIDPattern.MatchString(entry.RepairID) {
			return &opsError{
				message: fmt.Sprintf(
					"entry %d repair_id %q is not a stable repair ID",
					index,
					entry.RepairID,
				),
			}
		}

		if repairIDs[entry.RepairID] {
			return &opsError{message: fmt.Sprintf("repair_id %s repeats", entry.RepairID)}
		}

		repairIDs[entry.RepairID] = true
		if entry.NodeID == uuid.Nil {
			return repairNodeIDMissingError{RepairID: entry.RepairID}
		}

		if nodeIDs[entry.NodeID] {
			return &opsError{
				message: fmt.Sprintf(
					"repair %s repeats node %s; combine its changes into one entry",
					entry.RepairID,
					entry.NodeID,
				),
			}
		}

		nodeIDs[entry.NodeID] = true
		if reason := entryProblem(entry); reason != "" {
			return &opsError{message: fmt.Sprintf("repair %s: %s", entry.RepairID, reason)}
		}
	}

	return nil
}
