package ops

import (
	"context"
	"fmt"
	"log/slog"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/domain/node"
)

func previewRepairEntry(
	ctx context.Context,
	reader repairStateReader,
	entry NodeIntegrityEntry,
) (NodeIntegrityEntryPreview, error) {
	preview := NodeIntegrityEntryPreview{
		RepairID:  entry.RepairID,
		NodeID:    entry.NodeID,
		NodeType:  entry.NodeType,
		Classes:   entry.Classes,
		Status:    RepairPreviewUnresolved,
		Phase:     "",
		NextPhase: "",
		Reason:    entry.Reason,
		Result:    entry.Result,
		Report:    entry.Report,
		Delete:    entry.Delete,
	}
	if entry.Status == RepairEntryUnresolved {
		return preview, nil
	}

	checkpoint, err := reader.RepairCheckpoint(ctx, entry.RepairID)
	if err != nil {
		wrapped := fmt.Errorf("read checkpoint of repair %s: %w", entry.RepairID, err)
		slog.ErrorContext(
			ctx,
			"repair.checkpoint.read_failed",
			slog.String("err", wrapped.Error()),
			slog.String("repair_id", entry.RepairID),
		)

		return preview, wrapped
	}

	current := node.RepairPhase("")
	if checkpoint != nil {
		current = checkpoint.Phase
		preview.Phase = current
	}

	next, known := nextRepairPhase(entry, current)
	preview.NextPhase = next
	if checkpoint != nil &&
		(!known || checkpoint.SourceDigest != entry.Source.PrimaryDigest || checkpoint.NodeID != entry.NodeID) {
		preview.Status = RepairPreviewConflicted
		preview.Reason = "the stored checkpoint belongs to another source or phase plan"

		return preview, nil
	}

	if checkpoint != nil && next == "" {
		preview.Status, preview.Reason = RepairPreviewCompleted, ""

		return preview, nil
	}

	evidence, err := readRepairEvidence(ctx, reader, entry)
	if err != nil {
		return preview, err
	}

	if checkpoint != nil {
		evidence = withoutReportComment(evidence, checkpoint.CommentID)
	}

	reason, err := staleEvidence(ctx, entry, evidence)
	if err != nil {
		return preview, err
	}

	switch {
	case reason != "":
		preview.Status, preview.Reason = RepairPreviewConflicted, reason
	case checkpoint != nil:
		preview.Status, preview.Reason = RepairPreviewInProgress, ""
	default:
		preview.Status, preview.Reason = RepairPreviewPlanned, ""
	}

	return preview, nil
}

func staleEvidence(
	ctx context.Context,
	entry NodeIntegrityEntry,
	evidence fdbadapter.RepairEvidence,
) (string, error) {
	if !evidence.Node.Found {
		return "stale primary record: the node does not exist", nil
	}

	current, err := sourceFromEvidence(ctx, evidence)
	if err != nil {
		return "", err
	}

	frozen := entry.Source
	switch {
	case current.PrimaryDigest != frozen.PrimaryDigest:
		return "stale primary record: the primary digest changed", nil
	case current.GraphDigest != frozen.GraphDigest:
		return "stale graph: an edge or a related record changed", nil
	case current.MetadataEpoch != frozen.MetadataEpoch:
		return "stale metadata: the metadata epoch changed", nil
	}

	return graphProblem(entry, evidence), nil
}
