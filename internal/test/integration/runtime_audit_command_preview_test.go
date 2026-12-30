package integration_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/response"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
	auditadapter "goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/testenv"
)

// previewCommandTarget is the resource URI that the dry run of the metadata
// name index backfill records as its read target.
const previewCommandTarget = "tack:command/" + string(audit.VerbOpsBackfillMetadataNameIndex)

// TestRuntimeAuditGeneratedPreviewRecordsRead runs the dry run of a generated
// command that scans FoundationDB with a deploy commit. It requires one
// completed format 2 read event in the operator outbox with the command
// resource as its target and the digest of the JSON result that the command
// printed. The real relay must then publish the event and delete its outbox
// records, which requires the published digest to match the read receipt.
func TestRuntimeAuditGeneratedPreviewRecordsRead(t *testing.T) {
	tidbDSN := tidbtest.Engine.TiDB(t)
	cfg := &config.Config{
		DatabaseURL:           tidbDSN,
		FDBClusterFile:        testenv.FoundationDB(t),
		FDBTransactionTimeout: 5 * time.Second,
	}
	pool := tidbtest.Engine.TiDBPool(t, tidbDSN)
	factory := cli.System(cfg)
	var output bytes.Buffer
	factory.Out, factory.Err = &output, &bytes.Buffer{}
	factory.SetAuditOutbox(auditadapter.NewTiDBOutbox(pool))
	root := repairCommandRoot(factory)
	operatorID := uuid.Must(uuid.NewV7())
	root.SetArgs([]string{
		"--output",
		"json",
		"--operator-id",
		operatorID.String(),
		"--operator-email",
		"preview@example.com",
		"--operator-name",
		"Preview Test",
		"--deploy-commit",
		"tack-583-preview",
		"ops",
		"backfill",
		"once-metadata-name-index",
	})
	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("the metadata name index dry run failed: %v\n%s", err, output.String())
	}

	printedPayload(t, output.Bytes())
	events := readOutboxEvents(t, pool, audit.VerbOpsBackfillMetadataNameIndex, operatorID)
	if len(events) != 1 {
		t.Fatalf(
			"the dry run recorded %d events instead of one read event: %+v",
			len(events),
			events,
		)
	}

	event := events[0]
	eventContext := event.Context
	if err := audit.ValidateEvent(event); err != nil {
		t.Fatalf("the dry run read event is not valid: %v", err)
	}

	if eventContext.OperationClass != audit.OperationRead ||
		event.Outcome != audit.OutcomeAttempted || eventContext.Phase != audit.PhaseAttempt ||
		eventContext.Read != nil || event.Error != nil ||
		eventContext.Target == nil ||
		eventContext.Target.URI != previewCommandTarget {
		t.Fatalf(
			"the dry run event has context %+v and outcome %s instead of a completed read of %s",
			eventContext,
			event.Outcome,
			previewCommandTarget,
		)
	}

	stack := startRuntimeAuditStack(t)
	startOutboxRelay(t, stack)
	stack.waitForRow(t, event.EventID)
	waitFor(
		t,
		"deletion of the preview outbox row",
		func() bool { return countRows(t, pool, outboxRowsQuery, event.EventID) == 0 },
	)
}

// printedPayload returns the compact result of the JSON document that a dry
// run printed after its preamble.
func printedPayload(t *testing.T, printed []byte) []byte {
	t.Helper()
	start := bytes.IndexByte(printed, '{')
	if start < 0 {
		t.Fatalf("the dry run did not print a JSON document:\n%s", printed)
	}

	var document response.JSONDocument
	if err := json.Unmarshal(printed[start:], &document); err != nil {
		t.Fatalf("decoding the dry run document %q failed: %v", printed, err)
	}

	var compact bytes.Buffer
	if err := json.Compact(&compact, document.Result); err != nil {
		t.Fatalf("compacting the dry run result %s failed: %v", document.Result, err)
	}

	return compact.Bytes()
}
