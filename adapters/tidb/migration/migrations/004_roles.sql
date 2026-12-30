-- +goose NO TRANSACTION
-- +goose Up
CREATE ROLE IF NOT EXISTS 'tack_app';
CREATE ROLE IF NOT EXISTS 'tack_audit_operator';
CREATE ROLE IF NOT EXISTS 'tack_audit_publisher';
CREATE ROLE IF NOT EXISTS 'tack_audit_writer';
CREATE ROLE IF NOT EXISTS 'tack_audit_reader';
CREATE ROLE IF NOT EXISTS 'tack_audit_redactor';

GRANT SELECT, INSERT ON tack.users TO 'tack_app';
GRANT SELECT, INSERT, DELETE ON tack.api_tokens TO 'tack_app';
GRANT SELECT, INSERT, UPDATE (role), DELETE ON tack.org_members TO 'tack_app';
GRANT INSERT (group_id, event_id, event) ON audit.pending_events TO 'tack_app';
GRANT INSERT (group_id, event_id, event) ON audit.pending_events TO 'tack_audit_operator';

GRANT SELECT ON audit.outbox_groups TO 'tack_audit_publisher';
GRANT SELECT, DELETE ON audit.pending_events TO 'tack_audit_publisher';

GRANT SELECT, INSERT ON audit.events TO 'tack_audit_writer';
GRANT SELECT, INSERT, UPDATE ON audit.chain_heads TO 'tack_audit_writer';
GRANT SELECT, INSERT ON audit.notarizations TO 'tack_audit_writer';
GRANT SELECT, INSERT ON audit.pii TO 'tack_audit_writer';
GRANT SELECT, INSERT ON audit.event_parts TO 'tack_audit_writer';
GRANT SELECT, INSERT ON audit.completed_transports TO 'tack_audit_writer';
GRANT SELECT, INSERT ON audit.projected_events TO 'tack_audit_writer';
GRANT SELECT, INSERT, UPDATE ON audit.consumer_offsets TO 'tack_audit_writer';
GRANT SELECT, INSERT, DELETE, UPDATE (attempt_count, last_attempt_at, error)
    ON audit.events_dlq TO 'tack_audit_writer';
GRANT SELECT (id, last_used), UPDATE (last_used) ON tack.api_tokens TO 'tack_audit_writer';

GRANT SELECT ON audit.events TO 'tack_audit_reader';
GRANT SELECT ON audit.chain_heads TO 'tack_audit_reader';
GRANT SELECT ON audit.notarizations TO 'tack_audit_reader';
GRANT SELECT ON audit.pii TO 'tack_audit_reader';
GRANT SELECT ON audit.event_parts TO 'tack_audit_reader';
GRANT SELECT ON audit.projected_events TO 'tack_audit_reader';
GRANT SELECT ON audit.consumer_offsets TO 'tack_audit_reader';
GRANT SELECT ON audit.events_dlq TO 'tack_audit_reader';

GRANT SELECT, UPDATE (payload, redacted, redacted_at) ON audit.pii TO 'tack_audit_redactor';
