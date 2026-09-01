ALTER TABLE sessions
    DROP INDEX idx_sessions_user_updated,
    DROP COLUMN user_id;
