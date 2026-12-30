package audit

import (
	"context"

	"github.com/twmb/franz-go/pkg/kgo"
	coreaudit "goodkind.io/tack/core/audit"
)

// dlqReplayHeader identifies the header containing the original dead-letter
// topic/partition/offset key, independent of the replay record's Kafka offset.
const dlqReplayHeader = "tack-dlq-replay"

// replayOrigin returns the original key from a valid replay header. Invalid
// headers log once and do not prevent fresh-record processing. The ledger's
// identity claim still rejects duplicate event IDs.
func replayOrigin(ctx context.Context, rec *kgo.Record) *coreaudit.DeadLetterKey {
	for _, header := range rec.Headers {
		if header.Key != dlqReplayHeader {
			continue
		}

		key, err := coreaudit.ParseDeadLetterKey(ctx, string(header.Value), rec.Offset)
		if err != nil {
			return nil
		}

		return &key
	}

	return nil
}
