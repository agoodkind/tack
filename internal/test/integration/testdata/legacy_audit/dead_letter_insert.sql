INSERT IGNORE INTO audit.events_dlq (received_at, topic, `partition`, `offset`, payload, error, attempt_count, last_attempt_at)
VALUES (UTC_TIMESTAMP(6), ?, ?, ?, ?, ?, 0, NULL)
