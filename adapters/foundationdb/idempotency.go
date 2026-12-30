package foundationdb

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func decodeIdempotencyRecord(key string, raw []byte) (*node.IdempotencyRecord, error) {
	if id, err := uuid.FromBytes(raw); err == nil {
		return &node.IdempotencyRecord{
			Key:         key,
			NodeID:      id,
			Fingerprint: "",
			CreatedAt:   time.Time{},
			Source:      "",
		}, nil
	}

	var record node.IdempotencyRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		slog.Error("node.idempotency.decode_failed", slog.Any("err", err))

		return nil, fmt.Errorf("decode idempotency record: %w", err)
	}

	record.Key = key

	return &record, nil
}
