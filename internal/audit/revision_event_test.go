package audit_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/audit"
)

func TestRevisionEventUsesRecordDigestsAndSupportsLastChange(t *testing.T) {
	orgID, actorID, nodeID := uuid.New(), uuid.New(), uuid.New()
	var actor audit.Actor
	actor.Type, actor.ID, actor.Email = audit.ActorUser, actorID, "private@example.org"
	operation, err := audit.NewMutationOperation(actor, audit.SourceMCP, "private request")
	if err != nil {
		t.Fatalf("create mutation operation: %v", err)
	}

	operation.Context.OrgID = orgID
	operation.Extra = json.RawMessage(`{"reason":"private argument"}`)
	var target audit.Target
	target.Kind, target.ID, target.NodeType = audit.TargetKindNode, nodeID, "work"
	target.Name = "private title"
	before := json.RawMessage(`{"name":"private old title"}`)
	after := json.RawMessage(`{"name":"private new title"}`)
	change, err := audit.NewChange(uuid.New(), target, before, after)
	if err != nil {
		t.Fatalf("create change: %v", err)
	}

	event, err := audit.RevisionEvent(
		operation,
		change,
		operation.Context.StartedAt.Add(time.Second),
	)
	if err != nil {
		t.Fatalf("build revision event: %v", err)
	}

	event.Context.CommitVersion = "000000000000000000010000"
	encoded, err := audit.MarshalEvent(event)
	if err != nil {
		t.Fatalf("encode revision event: %v", err)
	}

	if bytes.Contains(encoded, []byte("private")) {
		t.Fatal("revision event includes customer content")
	}

	delta := event.Delta
	beforeHash, afterHash := sha256.Sum256(before), sha256.Sum256(after)
	if delta == nil || delta.BeforeSHA256 != hex.EncodeToString(beforeHash[:]) ||
		delta.AfterSHA256 != hex.EncodeToString(afterHash[:]) {
		t.Fatalf("revision digests do not match encoded records: %+v", delta)
	}

	var row audit.Row
	row.OrgID, row.ActorID, row.ActorKind = orgID, actorID, 1
	row.EventID, row.Action, row.EventTime = event.EventID, event.Verb, event.OccurredAt
	row.EntityID, row.EntityKind = event.Entity.ID, event.Entity.Type
	row.Context, row.Outcome, row.Delta = event.Context, event.Outcome, delta
	deriver := audit.NewLastChangeDeriver(nodeID, "/name")
	read := func(_ context.Context, org uuid.UUID, digest string) ([]byte, error) {
		if org == orgID {
			switch digest {
			case delta.BeforeSHA256:
				return before, nil
			case delta.AfterSHA256:
				return after, nil
			}
		}

		return nil, fmt.Errorf("unexpected revision read in org %s for %s", org, digest)
	}
	if err := deriver.AddRevision(t.Context(), row, read); err != nil {
		t.Fatalf("read revision change: %v", err)
	}

	fields := deriver.Report(false).Fields
	if len(fields) != 1 || fields[0].Change == nil || fields[0].Change.EventID != event.EventID {
		t.Fatalf("last change report does not include the revision: %+v", fields)
	}

	delta.After = after
	if err := audit.ValidateEvent(event); err == nil {
		t.Fatal("event validation accepted a record value in revision format")
	}
}
