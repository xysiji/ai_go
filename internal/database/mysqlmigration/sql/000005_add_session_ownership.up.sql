ALTER TABLE sessions
    ADD COLUMN user_id BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER id,
    ADD KEY idx_sessions_user_updated (user_id, updated_at);
