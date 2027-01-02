-- 每个知识库独立定义元数据字段，复合外键防止跨租户或跨库关联。
CREATE TABLE knowledge (
    id bigint PRIMARY KEY CHECK (id > 0),
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    type text NOT NULL CHECK (type IN ('general','wiki','faq')),
    status text NOT NULL DEFAULT 'enabled' CHECK (status IN ('enabled','disabled')),
    graph_enabled boolean NOT NULL DEFAULT false,
    metadata_schema jsonb NOT NULL DEFAULT '[]',
    processing jsonb NOT NULL DEFAULT '{}',
    models jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    UNIQUE (tenant_id, id)
);

COMMENT ON COLUMN knowledge.id IS '知识库ID';
COMMENT ON COLUMN knowledge.tenant_id IS '租户ID';
COMMENT ON COLUMN knowledge.name IS '知识库名称';
COMMENT ON COLUMN knowledge.type IS '知识库类型';
COMMENT ON COLUMN knowledge.status IS '知识库状态';
COMMENT ON COLUMN knowledge.graph_enabled IS '是否启用知识图谱';
COMMENT ON COLUMN knowledge.metadata_schema IS '知识元数据字段定义';
COMMENT ON COLUMN knowledge.processing IS '内容处理配置';
COMMENT ON COLUMN knowledge.models IS '模型用途与模型引用的映射';
COMMENT ON COLUMN knowledge.created_at IS '创建时间';
COMMENT ON COLUMN knowledge.updated_at IS '更新时间';
COMMENT ON COLUMN knowledge.deleted_at IS '软删除时间';

-- 动态字段值只在知识表中保存一份，分块数量增加时无需重复存储。
CREATE TABLE knowledge_item (
    id bigint PRIMARY KEY CHECK (id > 0),
    tenant_id bigint NOT NULL,
    knowledge_id bigint NOT NULL,
    content_type text NOT NULL,
    title text NOT NULL,
    uri text NOT NULL,
    content_hash text NOT NULL DEFAULT '',
    metadata jsonb NOT NULL DEFAULT '{}',
    artifacts jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(artifacts) = 'object'),
    status text NOT NULL DEFAULT 'enabled' CHECK (status IN ('enabled','disabled')),
    process_status text NOT NULL DEFAULT 'pending' CHECK (process_status IN ('pending','ready','failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    UNIQUE (tenant_id, knowledge_id, id),
    FOREIGN KEY (tenant_id, knowledge_id) REFERENCES knowledge (tenant_id, id)
);

COMMENT ON TABLE knowledge_item IS '知识表';
COMMENT ON COLUMN knowledge_item.id IS '知识ID';
COMMENT ON COLUMN knowledge_item.tenant_id IS '租户ID';
COMMENT ON COLUMN knowledge_item.knowledge_id IS '知识库ID';
COMMENT ON COLUMN knowledge_item.content_type IS '原始资源内容类型';
COMMENT ON COLUMN knowledge_item.title IS '知识标题';
COMMENT ON COLUMN knowledge_item.content_hash IS '原始内容哈希值';
COMMENT ON COLUMN knowledge_item.uri IS '原始资源地址';
COMMENT ON COLUMN knowledge_item.metadata IS '知识动态元数据';
COMMENT ON COLUMN knowledge_item.artifacts IS '解析产物地址';
COMMENT ON COLUMN knowledge_item.status IS '知识启停状态';
COMMENT ON COLUMN knowledge_item.process_status IS '知识处理状态';
COMMENT ON COLUMN knowledge_item.created_at IS '创建时间';
COMMENT ON COLUMN knowledge_item.updated_at IS '更新时间';
COMMENT ON COLUMN knowledge_item.deleted_at IS '软删除时间';

-- 共享 GIN 索引用于 JSONB 包含查询。高频范围条件可单独建立表达式索引。
CREATE INDEX knowledge_item_filter ON knowledge_item USING gin (metadata jsonb_path_ops)
    WHERE deleted_at IS NULL;

-- 每条知识只保留当前分块，在同一事务中全量替换。
CREATE TABLE knowledge_chunk (
    id bigint PRIMARY KEY CHECK (id > 0),
    tenant_id bigint NOT NULL,
    knowledge_id bigint NOT NULL,
    item_id bigint NOT NULL,
    index integer NOT NULL CHECK (index >= 0),
    parent_index integer CHECK (parent_index >= 0 AND parent_index < index),
    type text NOT NULL,
    content text NOT NULL,
    locations jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(locations) = 'array'),
    metadata jsonb NOT NULL DEFAULT '{}',
    status text NOT NULL DEFAULT 'enabled' CHECK (status IN ('enabled','disabled')),
    UNIQUE (tenant_id,knowledge_id,item_id,index),
    FOREIGN KEY (tenant_id, knowledge_id, item_id) REFERENCES knowledge_item (tenant_id, knowledge_id, id)
);

COMMENT ON COLUMN knowledge_chunk.id IS '分块ID';
COMMENT ON COLUMN knowledge_chunk.tenant_id IS '租户ID';
COMMENT ON COLUMN knowledge_chunk.knowledge_id IS '知识库ID';
COMMENT ON COLUMN knowledge_chunk.item_id IS '所属知识ID';
COMMENT ON COLUMN knowledge_chunk.index IS '分块序号';
COMMENT ON COLUMN knowledge_chunk.parent_index IS '父分块序号';
COMMENT ON COLUMN knowledge_chunk.type IS '分块类型';
COMMENT ON COLUMN knowledge_chunk.content IS '分块正文';
COMMENT ON COLUMN knowledge_chunk.locations IS '分块在原始资料中的位置';
COMMENT ON COLUMN knowledge_chunk.metadata IS '分块自身的元数据';
COMMENT ON COLUMN knowledge_chunk.status IS '分块状态';
