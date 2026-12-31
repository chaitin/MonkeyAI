ALTER TABLE knowledge_base_documents
    ADD COLUMN file_size_bytes bigint NOT NULL DEFAULT 0 CHECK (file_size_bytes >= 0),
    ADD COLUMN image_size_bytes bigint NOT NULL DEFAULT 0 CHECK (image_size_bytes >= 0);
