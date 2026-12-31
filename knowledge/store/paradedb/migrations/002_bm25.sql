-- Apply after postgres/migrations/001_store.sql.
CREATE EXTENSION IF NOT EXISTS pg_search;
CREATE INDEX knowledge_chunk_bm25 ON knowledge_chunk
    USING paradedb (id, tenant_id, knowledge_id, item_id, (content::pdb.jieba));
