package ops

import (
	"context"
	"log/slog"

	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

func (runner repairPhaseRunner) exportPhase(ctx context.Context, run repairPhaseRun) error {
	checkpoint := run.checkpoint(node.RepairPhaseExported)
	digest, err := exportRepairNode(
		ctx,
		runner.exports,
		run.entry,
		run.manifestDigest,
		run.operator.ID,
	)
	if err != nil {
		return err
	}

	checkpoint.Next.ExportPath, checkpoint.Next.ExportDigest = run.entry.Delete.ExportFile, digest
	if err := runner.checkpoints.AdvanceRepairCheckpoint(
		ctx,
		checkpoint.Previous,
		checkpoint.Next,
	); err != nil {
		return repairMutationFailure(ctx, run.entry, "record the verified export", err)
	}

	return nil
}

// deletePhase reads the export back, requires its digest and relationships
// to match the exported checkpoint and the current node, and deletes exactly
// the node through [node.Mutator.DeleteNode]. The same transaction
// completes the checkpoint. A read after the commit must not find the node.
func (runner repairPhaseRunner) deletePhase(ctx context.Context, run repairPhaseRun) error {
	frozen, err := frozenRepairSource(ctx, run.entry)
	if err != nil {
		return err
	}

	exported, err := readVerifiedExport(ctx, run)
	if err != nil {
		return err
	}

	snapshot, _, err := readRepairSnapshot(ctx, runner.mutator, run.entry, frozen)
	if err != nil {
		return err
	}

	outgoing, incoming, err := exportedEdgeExpectations(ctx, run.entry, exported, snapshot)
	if err != nil {
		return err
	}

	checkpoint := run.checkpoint(node.RepairPhaseCompleted)
	plan := node.DeletionPlan{
		OrgID:   frozen.orgID,
		NodeID:  run.entry.NodeID,
		ActorID: run.operator.ID,
		Source:  node.SourceExpectation{Absent: false, PrimaryDigest: frozen.primaryDigest},
		Graph: node.GraphExpectation{
			Records:       nil,
			Relationships: outgoing,
			Incoming:      incoming,
		},
		Checkpoint: &checkpoint,
	}
	staged, err := stageRepairEvent(ctx, run, node.RepairPhaseCompleted)
	if err != nil {
		return err
	}

	if _, err := runner.mutator.DeleteNode(staged, plan); err != nil {
		return repairMutationFailure(ctx, run.entry, "delete the exported node", err)
	}

	after, _, err := readNodeSnapshot(
		ctx,
		runner.mutator,
		run.entry,
		frozen.orgID,
		run.entry.NodeID,
	)
	if err != nil {
		return err
	}

	if after.Exists {
		return repairRefused(
			ctx,
			run.entry,
			"a read after the delete still finds the node",
			domain.ErrConflict,
		)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"repair.node.deleted",
		slog.String("repair_id", run.entry.RepairID),
		slog.String("node_id", run.entry.NodeID.String()),
		slog.String("export_path", run.stored.ExportPath),
	)

	return nil
}
