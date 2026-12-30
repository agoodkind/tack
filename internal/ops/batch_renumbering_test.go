package ops

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/cli"
)

// partialRepairReport records one successful rename before a second fails.
func partialRepairReport(orgID uuid.UUID) RepairReferenceReport {
	nodeID := uuid.MustParse("019dc5ed-eac1-7ab4-b86b-cebc6ce06de8")

	return RepairReferenceReport{
		Renumbered: []ReferenceRename{
			{OrgID: orgID, NodeID: nodeID, From: "APP-10", To: "APP-18"},
		},
		Counters: nil,
		Keys:     nil,
	}
}

// TestRenumberGroupReturnsTheRenamesItAppliedBeforeFailing checks that the
// result includes each rename committed in its own FDB transaction before a
// later failure. The caller must record those changes in the ledger.
func TestRenumberGroupReturnsTheRenamesItAppliedBeforeFailing(t *testing.T) {
	first := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	second := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	third := uuid.MustParse("00000000-0000-0000-0000-000000000003")
	failure := errors.New("allocate replacement value: transaction too old")
	calls := 0

	renamed, err := renumberGroupNodes(
		[]uuid.UUID{first, second, third},
		0,
		func(nodeID uuid.UUID) (ReferenceRename, error) {
			calls++
			if nodeID == third {
				return ReferenceRename{}, failure
			}

			return ReferenceRename{NodeID: nodeID, From: "APP-1", To: "APP-9"}, nil
		},
	)

	if !errors.Is(err, failure) {
		t.Fatalf("err = %v, want the rename failure", err)
	}

	if calls != 2 {
		t.Fatalf(
			"renameOne calls = %d, want 2: the retained node is skipped and the run stops at the failure",
			calls,
		)
	}

	if len(renamed) != 1 || renamed[0].NodeID != second {
		t.Fatalf("renamed = %+v, want the one rename committed before the failure", renamed)
	}
}

// TestRepairFaultIsRefusedOutsideATestbed checks that the fault flag requires
// the QA generator's target marker. Partial repairs are permitted only in
// disposable environments, never production.
func TestRepairFaultIsRefusedOutsideATestbed(t *testing.T) {
	for _, target := range []string{"", "prod", "production"} {
		factory := &cli.Factory{Cfg: &config.Config{DatagenAllowTarget: target}}
		if err := checkRepairFaultAllowed(context.Background(), factory, 1); err == nil {
			t.Fatalf("target %q accepted the fault flag", target)
		}
	}

	for _, target := range []string{"qa", "local"} {
		factory := &cli.Factory{Cfg: &config.Config{DatagenAllowTarget: target}}
		if err := checkRepairFaultAllowed(context.Background(), factory, 1); err != nil {
			t.Fatalf("target %q refused the fault flag: %v", target, err)
		}
	}

	// Ordinary repairs do not require the marker when the fault flag is absent.
	factory := &cli.Factory{Cfg: &config.Config{DatagenAllowTarget: ""}}
	if err := checkRepairFaultAllowed(context.Background(), factory, 0); err != nil {
		t.Fatalf("an ordinary run was refused: %v", err)
	}
}

// TestUnrecordedLoggingKeepsEveryIdentityInBoundedBatches checks complete
// fallback logging with bounded line sizes. A rerun cannot rediscover renamed
// nodes, and a recording failure prevents writing the command report. Batching
// must preserve every identity without one log line per change.
func TestUnrecordedLoggingKeepsEveryIdentityInBoundedBatches(t *testing.T) {
	var recorded bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(
		slog.New(
			slog.NewTextHandler(
				&recorded,
				&slog.HandlerOptions{
					AddSource:   false,
					Level:       slog.LevelError,
					ReplaceAttr: nil,
				},
			),
		),
	)
	t.Cleanup(func() { slog.SetDefault(previous) })

	report := RepairReferenceReport{Renumbered: nil, Counters: nil, Keys: nil}

	for i := range 500 {
		report.Renumbered = append(
			report.Renumbered,
			ReferenceRename{
				OrgID:  uuid.Nil,
				NodeID: uuid.New(),
				From:   "APP-" + strconv.Itoa(i),
				To:     "APP-" + strconv.Itoa(1000+i),
			},
		)
	}

	logUnrecordedRepair(context.Background(), report, errors.New("outbox unavailable"))

	logged := recorded.String()
	// Check every rename, including the first and last. Sampling would omit
	// identities that a rerun cannot recover.
	for _, rename := range report.Renumbered {
		if !strings.Contains(logged, rename.NodeID.String()) {
			t.Fatalf(
				"rename %s is missing from the log; its change is unrecorded and unrecoverable",
				rename.NodeID,
			)
		}
	}

	// Five hundred identities require ten batches of fifty and one summary.
	lines := strings.Count(logged, "\n")
	if lines != 11 {
		t.Fatalf("log lines = %d, want 11: one summary plus ten batches of fifty", lines)
	}

	if !strings.Contains(logged, "batch=10") || !strings.Contains(logged, "batches=10") {
		t.Fatalf(
			"log = %s, want each line to identify its position for detecting truncation",
			logged,
		)
	}

	if !strings.Contains(logged, "total=500") {
		t.Fatalf("log = %s, want the exact total", logged)
	}
}
