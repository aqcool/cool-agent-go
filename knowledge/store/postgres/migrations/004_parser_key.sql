ALTER TABLE knowledge_item ADD COLUMN parser_key TEXT NOT NULL DEFAULT '';
COMMENT ON COLUMN knowledge_item.parser_key IS '解析器标识';
