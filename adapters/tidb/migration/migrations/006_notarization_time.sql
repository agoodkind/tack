-- +goose NO TRANSACTION
-- +goose Up
CREATE INDEX IF NOT EXISTS notarizations_time_org
    ON audit.notarizations (notarized_at, org_id);
