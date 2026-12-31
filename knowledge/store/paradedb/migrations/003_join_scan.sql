-- Optional after 002_bm25.sql. Run in one transaction during a maintenance window.
-- Join Scan needs every join and filter column indexed on all three tables.
CREATE INDEX knowledge_search ON knowledge
    USING paradedb (id, tenant_id, (status::pdb.literal), deleted_at);
CREATE INDEX knowledge_item_search ON knowledge_item
    USING paradedb (id, tenant_id, knowledge_id, (status::pdb.literal), (process_status::pdb.literal), deleted_at);

-- Only one ParadeDB index is allowed per table.
DROP INDEX knowledge_chunk_bm25;
CREATE INDEX knowledge_chunk_bm25 ON knowledge_chunk
    USING paradedb (id, tenant_id, knowledge_id, item_id, (status::pdb.literal),
                    (content::pdb.jieba('pnorms=true')));
