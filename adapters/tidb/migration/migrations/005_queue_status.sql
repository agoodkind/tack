-- +goose NO TRANSACTION
-- +goose Up
GRANT SELECT (created_at) ON audit.pending_events TO 'tack_audit_reader';
GRANT SELECT ON audit.completed_transports TO 'tack_audit_reader';
