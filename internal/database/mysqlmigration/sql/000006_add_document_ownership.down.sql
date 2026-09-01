ALTER TABLE knowledge_documents
    DROP INDEX idx_documents_user_updated,
    DROP COLUMN user_id;
