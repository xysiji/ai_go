ALTER TABLE knowledge_documents
    ADD COLUMN user_id BIGINT UNSIGNED NOT NULL DEFAULT 0 FIRST,
    ADD KEY idx_documents_user_updated (user_id, updated_at);
