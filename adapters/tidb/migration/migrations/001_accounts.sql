-- +goose NO TRANSACTION
-- +goose Up
CREATE TABLE IF NOT EXISTS tack.users (
    id BINARY(16) PRIMARY KEY,
    email VARBINARY(3072) NOT NULL UNIQUE,
    display_name LONGTEXT NOT NULL,
    avatar_url LONGTEXT,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
);

CREATE TABLE IF NOT EXISTS tack.api_tokens (
    id BINARY(16) PRIMARY KEY,
    user_id BINARY(16) NOT NULL,
    token_hash BINARY(32) NOT NULL UNIQUE,
    label LONGTEXT NOT NULL,
    last_used DATETIME(6),
    expires_at DATETIME(6),
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY tokens_user_created (user_id, created_at DESC),
    CONSTRAINT tokens_user FOREIGN KEY (user_id) REFERENCES tack.users (id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS tack.org_members (
    id BINARY(16) PRIMARY KEY,
    org_id BINARY(16) NOT NULL,
    user_id BINARY(16) NOT NULL,
    role SMALLINT NOT NULL DEFAULT 15,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY members_org_user (org_id, user_id),
    KEY members_user_org (user_id, org_id),
    CONSTRAINT members_user FOREIGN KEY (user_id) REFERENCES tack.users (id) ON DELETE CASCADE
);
