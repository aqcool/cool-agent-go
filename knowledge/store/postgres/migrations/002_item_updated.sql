CREATE INDEX knowledge_item_updated ON knowledge_item (tenant_id, knowledge_id, updated_at, id)
    WHERE deleted_at IS NULL;
