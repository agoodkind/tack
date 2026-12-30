package ops

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

type repairPhaseRun struct {
	manifestDigest string
	operator       audit.OperatorPrincipal
	entry          NodeIntegrityEntry
	stored         *node.RepairCheckpoint
}

func (run repairPhaseRun) checkpoint(phase node.RepairPhase) node.CheckpointWrite {
	write := node.CheckpointWrite{
		Previous: "",
		Next: node.RepairCheckpoint{
			RepairID:       run.entry.RepairID,
			ManifestDigest: run.manifestDigest,
			NodeID:         run.entry.NodeID,
			SourceDigest:   run.entry.Source.PrimaryDigest,
			Phase:          phase,
			ActorID:        run.operator.ID,
			UpdatedAt:      clock.Now().UTC(),

			CommentID:     uuid.UUID{},
			ContentDigest: "",
			ExportPath:    "",
			ExportDigest:  "",
			ResultDigest:  "",
		},
	}
	if run.stored != nil {
		write.Previous = run.stored.Phase
		write.Next.CommentID, write.Next.ContentDigest = run.stored.CommentID, run.stored.ContentDigest
		write.Next.ExportPath, write.Next.ExportDigest = run.stored.ExportPath, run.stored.ExportDigest
	}

	return write
}

// repairFrozen contains the values that each node change of one entry reads
// from the frozen source.
type repairFrozen struct {
	orgID         uuid.UUID
	primaryDigest node.Digest
	metadataEpoch int64
}

func frozenRepairSource(ctx context.Context, entry NodeIntegrityEntry) (repairFrozen, error) {
	frozen := repairFrozen{orgID: uuid.Nil, primaryDigest: node.Digest{}, metadataEpoch: 0}
	var primary node.Node
	if err := json.Unmarshal(entry.Source.Primary, &primary); err != nil {
		return frozen, repairRefused(
			ctx,
			entry,
			"the frozen primary record is not a node record",
			domain.ErrInvalidArgument,
		)
	}

	digest, err := decodeRepairDigest(entry.Source.PrimaryDigest)
	if err != nil {
		return frozen, repairRefused(ctx, entry, err.Error(), domain.ErrInvalidArgument)
	}

	epochText, found := strings.CutPrefix(entry.Source.MetadataEpoch, primary.OrgID.String()+"=")
	epoch, parseErr := strconv.ParseInt(epochText, 10, 64)
	if !found || parseErr != nil {
		return frozen, repairRefused(
			ctx,
			entry,
			fmt.Sprintf(
				"metadata epoch %q is not an epoch of organization %s",
				entry.Source.MetadataEpoch,
				primary.OrgID,
			),
			domain.ErrInvalidArgument,
		)
	}

	frozen.orgID, frozen.primaryDigest, frozen.metadataEpoch = primary.OrgID, digest, epoch

	return frozen, nil
}

func decodeRepairDigest(text string) (node.Digest, error) {
	var digest node.Digest
	decoded, err := hex.DecodeString(text)
	if err != nil || len(decoded) != len(digest) {
		return digest, &opsError{
			message: fmt.Sprintf("digest %q is not a hex SHA-256 digest", text),
		}
	}

	copy(digest[:], decoded)

	return digest, nil
}
