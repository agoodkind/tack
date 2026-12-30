-- +goose NO TRANSACTION
-- +goose Up
CREATE TABLE IF NOT EXISTS audit.events (
    org_id BINARY(16) NOT NULL,
    shard SMALLINT NOT NULL,
    event_time DATETIME(6) NOT NULL,
    event_id BINARY(16) NOT NULL,
    seq BIGINT NOT NULL,
    actor_id BINARY(16) NOT NULL,
    actor_kind SMALLINT NOT NULL,
    action TEXT NOT NULL,
    entity_kind TEXT NOT NULL,
    entity_id BINARY(16) NOT NULL,
    context LONGBLOB NOT NULL,
    delta LONGBLOB NOT NULL,
    pii_ref BINARY(16),
    prev_hash VARBINARY(32) NOT NULL,
    row_hash BINARY(32) NOT NULL,
    idempotency_key TEXT NOT NULL,
    outcome TEXT,
    error LONGBLOB,
    extra LONGBLOB,
    hash_version SMALLINT NOT NULL DEFAULT 1,
    relationship_source BINARY(16) GENERATED ALWAYS AS (
        CASE WHEN JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.target.kind')) = 'relationship'
            THEN UNHEX(REPLACE(JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.target.source_id')), '-', ''))
        END
    ) VIRTUAL,
    relationship_target BINARY(16) GENERATED ALWAYS AS (
        CASE WHEN JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.target.kind')) = 'relationship'
            THEN UNHEX(REPLACE(JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.target.target_id')), '-', ''))
        END
    ) VIRTUAL,
    PRIMARY KEY (org_id, shard, event_time, seq, event_id) CLUSTERED,
    UNIQUE KEY events_event_id_time (event_id, event_time),
    KEY events_seq (org_id, shard, seq),
    KEY events_org_time (org_id, event_time DESC),
    KEY events_actor_time (org_id, actor_id, event_time DESC),
    KEY events_entity_time (org_id, entity_id, entity_kind(64), event_time DESC),
    KEY events_action_time (org_id, action(128), event_time DESC),
    KEY events_relationship_source_time (org_id, relationship_source, event_time DESC),
    KEY events_relationship_target_time (org_id, relationship_target, event_time DESC)
);

CREATE TABLE IF NOT EXISTS audit.chain_heads (
    org_id BINARY(16) NOT NULL,
    shard SMALLINT NOT NULL,
    last_seq BIGINT NOT NULL,
    last_hash BINARY(32) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (org_id, shard) CLUSTERED
);

CREATE TABLE IF NOT EXISTS audit.notarizations (
    org_id BINARY(16) NOT NULL,
    notarized_at DATETIME(6) NOT NULL,
    merkle_root BINARY(32) NOT NULL,
    shard_heads LONGBLOB NOT NULL,
    signature BINARY(64) NOT NULL,
    signing_key TEXT NOT NULL,
    signing_host TEXT NOT NULL,
    PRIMARY KEY (org_id, notarized_at) CLUSTERED
);

CREATE TABLE IF NOT EXISTS audit.pii (
    pii_ref BINARY(16) PRIMARY KEY,
    payload LONGBLOB,
    redacted BOOLEAN NOT NULL DEFAULT FALSE,
    redacted_at DATETIME(6),
    subject_id BINARY(16),
    org_id BINARY(16),
    KEY pii_subject (org_id, subject_id)
);

CREATE TABLE IF NOT EXISTS audit.event_parts (
    org_id BINARY(16) NOT NULL,
    event_id BINARY(16) NOT NULL,
    part_index BIGINT NOT NULL,
    digest TEXT NOT NULL,
    payload LONGBLOB NOT NULL,
    PRIMARY KEY (org_id, event_id, part_index) CLUSTERED
);

CREATE TABLE IF NOT EXISTS audit.completed_transports (
    event_id BINARY(16) PRIMARY KEY,
    transport_digest TEXT NOT NULL,
    completed_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
);
