CREATE TABLE knowledge (
    id BIGINT PRIMARY KEY COMMENT '知识库ID' CHECK (id > 0),
    tenant_id BIGINT NOT NULL COMMENT '租户ID',
    name TEXT NOT NULL COMMENT '知识库名称',
    type VARCHAR(16) NOT NULL COMMENT '知识库类型' CHECK (type IN ('general','wiki','faq')),
    status VARCHAR(16) NOT NULL DEFAULT 'enabled' COMMENT '知识库状态' CHECK (status IN ('enabled','disabled')),
    graph_enabled BOOLEAN NOT NULL DEFAULT FALSE COMMENT '是否启用知识图谱',
    metadata_schema JSON NOT NULL DEFAULT (JSON_ARRAY()) COMMENT '知识元数据字段定义',
    processing JSON NOT NULL DEFAULT (JSON_OBJECT()) COMMENT '内容处理配置',
    models JSON NOT NULL DEFAULT (JSON_OBJECT()) COMMENT '模型用途与模型引用的映射',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) COMMENT '创建时间',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) COMMENT '更新时间',
    deleted_at DATETIME(6) COMMENT '软删除时间',
    UNIQUE (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE knowledge_item (
    id BIGINT PRIMARY KEY COMMENT '知识ID' CHECK (id > 0),
    tenant_id BIGINT NOT NULL COMMENT '租户ID',
    knowledge_id BIGINT NOT NULL COMMENT '知识库ID',
    content_type TEXT NOT NULL COMMENT '原始资源内容类型',
    title TEXT NOT NULL COMMENT '知识标题',
    uri TEXT NOT NULL COMMENT '原始资源地址',
    content_hash TEXT NOT NULL DEFAULT ('') COMMENT '原始内容哈希值',
    metadata JSON NOT NULL DEFAULT (JSON_OBJECT()) COMMENT '知识动态元数据',
    artifacts JSON NOT NULL DEFAULT (JSON_OBJECT()) COMMENT '解析产物地址' CHECK (JSON_TYPE(artifacts) = 'OBJECT'),
    status VARCHAR(16) NOT NULL DEFAULT 'enabled' COMMENT '知识启停状态' CHECK (status IN ('enabled','disabled')),
    process_status VARCHAR(16) NOT NULL DEFAULT 'pending' COMMENT '知识处理状态' CHECK (process_status IN ('pending','ready','failed')),
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) COMMENT '创建时间',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) COMMENT '更新时间',
    deleted_at DATETIME(6) COMMENT '软删除时间',
    UNIQUE (tenant_id, knowledge_id, id),
    FOREIGN KEY (tenant_id, knowledge_id) REFERENCES knowledge (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE knowledge_chunk (
    id BIGINT PRIMARY KEY COMMENT '分块ID' CHECK (id > 0),
    tenant_id BIGINT NOT NULL COMMENT '租户ID',
    knowledge_id BIGINT NOT NULL COMMENT '知识库ID',
    item_id BIGINT NOT NULL COMMENT '所属知识ID',
    `index` INT NOT NULL COMMENT '分块序号' CHECK (`index` >= 0),
    parent_index INT COMMENT '父分块序号',
    type TEXT NOT NULL COMMENT '分块类型',
    content LONGTEXT NOT NULL COMMENT '分块正文',
    locations JSON NOT NULL DEFAULT (JSON_ARRAY()) COMMENT '分块在原始资料中的位置' CHECK (JSON_TYPE(locations) = 'ARRAY'),
    metadata JSON NOT NULL DEFAULT (JSON_OBJECT()) COMMENT '分块自身的元数据',
    status VARCHAR(16) NOT NULL DEFAULT 'enabled' COMMENT '分块状态' CHECK (status IN ('enabled','disabled')),
    CHECK (parent_index >= 0 AND parent_index < `index`),
    UNIQUE (tenant_id, knowledge_id, item_id, `index`),
    FOREIGN KEY (tenant_id, knowledge_id, item_id) REFERENCES knowledge_item (tenant_id, knowledge_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
