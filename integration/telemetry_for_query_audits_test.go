package integration

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/audit"
)

// searchAuditPageSize limits the number of FoundationDB outbox entries that one read returns.
const searchAuditPageSize = 1000

// harnessOutboxTimeout limits the duration of each FoundationDB transaction for the harness outbox reader.
const harnessOutboxTimeout = 5 * time.Second

func harnessOutbox(t *testing.T, clusterFile string) *fdbadapter.OpsOutboxStore {
	t.Helper()
	stores, err := fdbadapter.NewStores(clusterFile, harnessOutboxTimeout)
	if err != nil {
		t.Fatalf("the test could not open the FoundationDB outbox: %v", err)
	}

	return stores.OpsOutbox
}

func requireSearchAuditInvocation(
	ctx context.Context,
	harness *MCPHarness,
	operationID uuid.UUID,
) error {
	if operationID == uuid.Nil {
		return errors.New("search did not assign an audit operation ID")
	}

	events, err := harnessReadEvents(ctx, harness, operationID.String())
	if err != nil {
		return err
	}

	if len(events) != 1 {
		return fmt.Errorf(
			"search operation %s recorded %d read events, want one",
			operationID,
			len(events),
		)
	}

	event := events[0]
	if event.Verb != string(audit.VerbNodeSearch) || event.Outcome != audit.OutcomeAttempted ||
		event.Context.Phase != audit.PhaseAttempt || event.Context.Read != nil ||
		event.Context.OrgID != harness.orgID || event.Context.OperationID != operationID ||
		event.Context.RequestID != "" {
		return fmt.Errorf(
			"search operation %s recorded an invalid attempt in event %s",
			operationID,
			event.EventID,
		)
	}

	return nil
}

var harnessReadScans sync.Map

// harnessReadScan records the FoundationDB outbox scan position and decoded
// read events. Each search adds change events to the outbox. Reading from the
// start for every search increases the scan work as the outbox grows.
type harnessReadScan struct {
	mutex     sync.Mutex
	mark      []byte
	envelopes map[string][]byte
	reads     map[string][]audit.Event
}

// The outbox records search attempts by operation ID. Each scan resumes
// after the last entry that the previous scan read.
func harnessReadEvents(
	ctx context.Context,
	harness *MCPHarness,
	lookupID string,
) ([]audit.Event, error) {
	if harness.outbox == nil {
		return nil, fmt.Errorf(
			"test harness for %s does not have a FoundationDB outbox reader",
			lookupID,
		)
	}

	stored, _ := harnessReadScans.LoadOrStore(
		harness.outbox,
		&harnessReadScan{
			mutex:     sync.Mutex{},
			mark:      nil,
			envelopes: map[string][]byte{},
			reads:     map[string][]audit.Event{},
		},
	)
	scan, _ := stored.(*harnessReadScan)
	scan.mutex.Lock()
	defer scan.mutex.Unlock()

	for {
		entries, err := harness.outbox.ReadOutboxFrom(ctx, scan.mark, searchAuditPageSize)
		if err != nil {
			return nil, fmt.Errorf("read the FoundationDB outbox: %w", err)
		}

		for _, entry := range entries {
			event, decoded := decodeOutboxEvent(entry.Event, scan.envelopes)
			if decoded && event.Context.OperationClass == audit.OperationRead {
				key := event.Context.RequestID
				if event.Verb == string(audit.VerbNodeSearch) {
					key = event.Context.OperationID.String()
				}

				scan.reads[key] = append(scan.reads[key], event)
			}
		}

		if len(entries) > 0 {
			scan.mark = entries[len(entries)-1].Mark
		}

		if len(entries) < searchAuditPageSize {
			return slices.Clone(scan.reads[lookupID]), nil
		}
	}
}

// harnessOutboxEvents returns events of class with requestID from the
// FoundationDB outbox.
func harnessOutboxEvents(
	ctx context.Context,
	harness *MCPHarness,
	requestID string,
	class audit.OperationClass,
) ([]audit.Event, error) {
	return harnessOutboxMatching(
		ctx,
		harness,
		requestID,
		func(event audit.Event) bool {
			return event.Context.RequestID == requestID && event.Context.OperationClass == class
		},
	)
}

// harnessOutboxMatching returns the FoundationDB outbox events that match
// accepts. It joins the parts of each multipart event before decoding the
// event. label identifies the request or tool in errors.
func harnessOutboxMatching(
	ctx context.Context,
	harness *MCPHarness,
	label string,
	accepts func(audit.Event) bool,
) ([]audit.Event, error) {
	if harness.outbox == nil {
		return nil, fmt.Errorf(
			"test harness for %s does not have a FoundationDB outbox reader",
			label,
		)
	}

	envelopes := map[string][]byte{}
	var events []audit.Event
	var mark []byte

	for {
		entries, err := harness.outbox.ReadOutboxFrom(ctx, mark, searchAuditPageSize)
		if err != nil {
			return nil, fmt.Errorf("read the FoundationDB outbox: %w", err)
		}

		for _, entry := range entries {
			if event, decoded := decodeOutboxEvent(entry.Event, envelopes); decoded &&
				accepts(event) {
				events = append(events, event)
			}
		}

		if len(entries) < searchAuditPageSize {
			return events, nil
		}

		mark = entries[len(entries)-1].Mark
	}
}
