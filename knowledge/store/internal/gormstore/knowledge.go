package gormstore

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func knowledgeQuery(db *gorm.DB, scope store.Scope) *gorm.DB {
	return db.Model(&model.Knowledge{}).
		Where("tenant_id = ? AND id = ?", scope.TenantID, scope.KnowledgeID)
}

// CreateKnowledge 创建默认启用的知识库。
func (s *Store) CreateKnowledge(ctx context.Context, tenantID int64, spec store.KnowledgeSpec) (*store.Knowledge, error) {
	row, err := knowledgeFromSpec(spec)
	if err != nil {
		return nil, err
	}
	row.TenantID = tenantID
	row.ID, err = s.nextID(ctx)
	if err != nil {
		return nil, err
	}

	err = writeReturning(s.db.WithContext(ctx), row, func(db *gorm.DB) *gorm.DB { return db.Create(row) })
	if err != nil {
		return nil, s.dbError(err)
	}
	knowledge := toKnowledge(*row)
	return &knowledge, nil
}

// GetKnowledge 可读取停用的知识库，排除已软删除的记录。
func (s *Store) GetKnowledge(ctx context.Context, scope store.Scope) (*store.Knowledge, error) {
	var row model.Knowledge
	query := knowledgeQuery(s.db.WithContext(ctx), scope)
	if err := query.Take(&row).Error; err != nil {
		return nil, s.dbError(err)
	}
	knowledge := toKnowledge(row)
	return &knowledge, nil
}

// ListKnowledge 按 ID 升序列出租户下的知识库。
func (s *Store) ListKnowledge(ctx context.Context, tenantID int64, page store.Page) (store.Result[store.Knowledge], error) {
	var result store.Result[store.Knowledge]
	limit, after, err := parsePage(page)
	if err != nil {
		return result, err
	}

	var rows []model.Knowledge
	query := s.db.WithContext(ctx).Model(&model.Knowledge{}).Where("tenant_id = ?", tenantID)
	readPage := func(query *gorm.DB) error {
		if after.ID != 0 {
			query = query.Where("id > ?", after.ID)
		}
		return query.Order("id ASC").Limit(limit + 1).Find(&rows).Error
	}

	if page.WithTotal {
		err = query.Transaction(func(tx *gorm.DB) error {
			total, err := countBeforeCursor(tx)
			if err != nil {
				return err
			}
			result.Total = total
			return readPage(tx)
		}, pageSnapshot)
	} else {
		err = readPage(query)
	}
	if err != nil {
		return store.Result[store.Knowledge]{}, s.dbError(err)
	}

	if len(rows) > limit {
		rows = rows[:limit]
		result.NextCursor, err = cursor{ID: rows[limit-1].ID}.encode()
		if err != nil {
			return store.Result[store.Knowledge]{}, err
		}
	}
	result.Rows = make([]store.Knowledge, len(rows))
	for i := range rows {
		result.Rows[i] = toKnowledge(rows[i])
	}
	return result, nil
}

// UpdateKnowledge 替换知识库配置，字段调整对已有知识的影响由上层处理。
func (s *Store) UpdateKnowledge(ctx context.Context, scope store.Scope, spec store.KnowledgeSpec) (*store.Knowledge, error) {
	row, err := knowledgeFromSpec(spec)
	if err != nil {
		return nil, err
	}

	// 显式选择可编辑字段，确保关闭图谱等零值更新也能写入。
	query := knowledgeQuery(s.db.WithContext(ctx), scope)
	err = writeReturning(query, row, func(db *gorm.DB) *gorm.DB {
		return db.Model(row).Select("Name", "Type", "GraphEnabled", "MetadataSchema", "Processing", "Models", "UpdatedAt").Updates(row)
	})
	if err != nil {
		return nil, s.dbError(err)
	}
	knowledge := toKnowledge(*row)
	return &knowledge, nil
}

// SetKnowledgeStatus 设置知识库状态，状态不变时跳过写入。
func (s *Store) SetKnowledgeStatus(ctx context.Context, scope store.Scope, status string) (*store.Knowledge, error) {
	if !validStatus(status) {
		return nil, invalid("knowledge status")
	}
	var row model.Knowledge
	query := knowledgeQuery(s.db.WithContext(ctx), scope)
	if err := s.updateStatus(query, &row, "status", status); err != nil {
		return nil, err
	}
	knowledge := toKnowledge(row)
	return &knowledge, nil
}

// DeleteKnowledge 软删除知识库，使所有下级记录立即不可见。
func (s *Store) DeleteKnowledge(ctx context.Context, scope store.Scope) error {
	query := knowledgeQuery(s.db.WithContext(ctx), scope)
	result := query.Delete(&model.Knowledge{})
	return s.dbError(checkWrite(result))
}

// 知识写入期间锁定库配置，避免字段定义在校验和保存之间发生变化。
func lockKnowledge(tx *gorm.DB, scope store.Scope, column string) (*model.Knowledge, error) {
	var row model.Knowledge
	err := knowledgeQuery(tx, scope).
		Select(column).
		Clauses(clause.Locking{Strength: "SHARE"}).
		Take(&row).Error
	return &row, err
}

func knowledgeFromSpec(spec store.KnowledgeSpec) (*model.Knowledge, error) {
	switch spec.Type {
	case "":
		spec.Type = store.KnowledgeTypeGeneral
	case store.KnowledgeTypeGeneral, store.KnowledgeTypeFAQ, store.KnowledgeTypeWiki:
	default:
		return nil, invalid("knowledge type")
	}
	if err := spec.MetadataSchema.Validate(); err != nil {
		return nil, err
	}

	if spec.MetadataSchema == nil {
		spec.MetadataSchema = store.MetadataSchema{}
	}
	if spec.Processing == nil {
		spec.Processing = map[string]any{}
	}
	if spec.Models == nil {
		spec.Models = map[string]string{}
	}
	return &model.Knowledge{
		Name:           spec.Name,
		Type:           spec.Type,
		GraphEnabled:   spec.GraphEnabled,
		MetadataSchema: spec.MetadataSchema,
		Processing:     spec.Processing,
		Models:         spec.Models,
	}, nil
}

func toKnowledge(row model.Knowledge) store.Knowledge {
	return store.Knowledge{
		Scope: store.Scope{TenantID: row.TenantID, KnowledgeID: row.ID},
		KnowledgeSpec: store.KnowledgeSpec{
			Name:           row.Name,
			Type:           row.Type,
			GraphEnabled:   row.GraphEnabled,
			MetadataSchema: row.MetadataSchema,
			Processing:     row.Processing,
			Models:         row.Models,
		},
		Status:    row.Status,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	}
}
