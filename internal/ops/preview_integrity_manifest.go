package ops

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// RepairPreviewStatus identifies an entry's state after comparison with
// current records and checkpoints.
type RepairPreviewStatus string

const (
	// RepairPreviewPlanned indicates that current evidence matches the
	// frozen source and the repair does not have a checkpoint.
	RepairPreviewPlanned RepairPreviewStatus = "planned"
	// RepairPreviewInProgress indicates that a checkpoint records an earlier
	// phase and current evidence permits the next phase.
	RepairPreviewInProgress RepairPreviewStatus = "in_progress"
	// RepairPreviewCompleted indicates that the checkpoint records the
	// final phase.
	RepairPreviewCompleted RepairPreviewStatus = "completed"
	// RepairPreviewConflicted indicates a conflict in current evidence or
	// the stored checkpoint.
	RepairPreviewConflicted RepairPreviewStatus = "conflicted"
	// RepairPreviewUnresolved identifies an entry with unresolved manifest
	// status.
	RepairPreviewUnresolved RepairPreviewStatus = "unresolved"
)

// RepairCheckpointReader reads a repair checkpoint by repair ID.
type RepairCheckpointReader interface {
	RepairCheckpoint(ctx context.Context, repairID string) (*node.RepairCheckpoint, error)
}

// NodeIntegrityEntryPreview records an entry's current status and next
// phase.
type NodeIntegrityEntryPreview struct {
	RepairID  string              `json:"repair_id"`
	NodeID    uuid.UUID           `json:"node_id"`
	NodeType  string              `json:"node_type"`
	Classes   []string            `json:"classes"`
	Status    RepairPreviewStatus `json:"status"`
	Phase     node.RepairPhase    `json:"phase,omitempty"`
	NextPhase node.RepairPhase    `json:"next_phase,omitempty"`
	Reason    string              `json:"reason,omitempty"`
	Result    RepairResult        `json:"result"`
	Report    *RepairReport       `json:"report,omitempty"`
	Delete    *RepairDelete       `json:"delete,omitempty"`
}

// NodeIntegrityPreview contains entry previews and status counts for a
// frozen manifest.
type NodeIntegrityPreview struct {
	ManifestDigest string                      `json:"manifest_digest"`
	Counts         map[RepairPreviewStatus]int `json:"counts"`
	Entries        []NodeIntegrityEntryPreview `json:"entries"`
}

type repairStateReader interface {
	RepairEvidenceReader
	RepairCheckpointReader
}

func previewNodeIntegrityManifest(
	ctx context.Context,
	reader repairStateReader,
	manifest NodeIntegrityManifest,
) (NodeIntegrityPreview, error) {
	preview := NodeIntegrityPreview{
		ManifestDigest: manifest.Digest,
		Counts:         map[RepairPreviewStatus]int{},
		Entries:        make([]NodeIntegrityEntryPreview, 0, len(manifest.Entries)),
	}
	for _, entry := range manifest.Entries {
		entryPreview, err := previewRepairEntry(ctx, reader, entry)
		if err != nil {
			return preview, err
		}

		preview.Counts[entryPreview.Status]++
		preview.Entries = append(preview.Entries, entryPreview)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"repair.manifest.previewed",
		slog.String("manifest_digest", manifest.Digest),
		slog.Int("planned", preview.Counts[RepairPreviewPlanned]),
		slog.Int("in_progress", preview.Counts[RepairPreviewInProgress]),
		slog.Int("completed", preview.Counts[RepairPreviewCompleted]),
		slog.Int("conflicted", preview.Counts[RepairPreviewConflicted]),
		slog.Int("unresolved", preview.Counts[RepairPreviewUnresolved]),
	)

	return preview, nil
}
