-- +goose NO TRANSACTION
-- +goose Up
CREATE TABLE IF NOT EXISTS audit.consumer_offsets (
    consumer_group VARBINARY(255) NOT NULL,
    topic VARBINARY(255) NOT NULL,
    `partition` INT NOT NULL,
    `offset` BIGINT NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (consumer_group, topic, `partition`) CLUSTERED
);

CREATE TABLE IF NOT EXISTS audit.projected_events (
    event_id BINARY(16) PRIMARY KEY,
    projected_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
);

CREATE TABLE IF NOT EXISTS audit.events_dlq (
    received_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    topic VARBINARY(255) NOT NULL,
    `partition` INT NOT NULL,
    `offset` BIGINT NOT NULL,
    payload LONGBLOB NOT NULL,
    error TEXT NOT NULL,
    attempt_count INT NOT NULL DEFAULT 0,
    last_attempt_at DATETIME(6),
    PRIMARY KEY (topic, `partition`, `offset`) CLUSTERED
);

CREATE TABLE IF NOT EXISTS audit.outbox_groups (
    group_id SMALLINT PRIMARY KEY
);

INSERT IGNORE INTO audit.outbox_groups (group_id)
WITH RECURSIVE seed_groups (group_id) AS (
    SELECT 0
    UNION ALL SELECT group_id + 1 FROM seed_groups WHERE group_id < 255
)
SELECT group_id FROM seed_groups;

CREATE TABLE IF NOT EXISTS audit.pending_events (
    group_id SMALLINT NOT NULL,
    event_id BINARY(16) NOT NULL,
    event LONGBLOB NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (group_id, created_at, event_id) CLUSTERED,
    UNIQUE KEY pending_event_id (event_id)
);
