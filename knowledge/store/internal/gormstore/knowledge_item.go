package gormstore

import (
	"context"
	"maps"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 仅限制租户和知识库 ID。调用方已在同一事务中确认知识库存在时使用。
func itemsInScope(db *gorm.DB, scope store.Scope) *gorm.DB {
	return db.Model(&model.KnowledgeItem{}).
		Where("tenant_id = ? AND knowledge_id = ?", scope.TenantID, scope.KnowledgeID)
}

// itemQuery 限定租户和知识库，并排除已软删除的知识库及其知识。
func itemQuery(db *gorm.DB, scope store.Scope) *gorm.DB {
	knowledge := knowledgeQuery(db, scope).Select("1")
	return itemsInScope(db, scope).Where("EXISTS (?)", knowledge)
}

// CreateItem 按当前知识库的字段定义校验元数据并应用默认值。
func (s *Store) CreateItem(ctx context.Context, scope store.Scope, input store.NewItem) (*store.Item, error) {
	row := itemFromSpec(input.ItemSpec)
	row.TenantID = scope.TenantID
	row.KnowledgeID = scope.KnowledgeID
	row.Artifacts = map[string]string{}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		knowledge, err := lockKnowledge(tx, scope, "metadata_schema")
		if err != nil {
			return err
		}
		row.Metadata, err = knowledge.MetadataSchema.Normalize(input.Metadata, true)
		if err != nil {
			return err
		}
		row.ID, err = s.nextID(ctx)
		if err != nil {
			return err
		}
		return writeReturning(tx, &row, func(db *gorm.DB) *gorm.DB { return db.Create(&row) })
	})
	if err != nil {
		return nil, s.dbError(err)
	}
	item := toItem(row)
	return &item, nil
}

// GetItem 读取单条知识及其当前处理状态。
func (s *Store) GetItem(ctx context.Context, scope store.Scope, itemID int64) (*store.Item, error) {
	var row model.KnowledgeItem
	query := itemQuery(s.db.WithContext(ctx), scope).Where("id = ?", itemID)
	if err := query.Take(&row).Error; err != nil {
		return nil, s.dbError(err)
	}
	item := toItem(row)
	return &item, nil
}

// GetItems 按输入 ID 首次出现的顺序批量返回知识。
func (s *Store) GetItems(ctx context.Context, scope store.Scope, ids []int64) ([]store.Item, error) {
	if len(ids) == 0 {
		return []store.Item{}, nil
	}
	var rows []model.KnowledgeItem
	query := itemQuery(s.db.WithContext(ctx), scope).Where("id IN ?", ids)
	if err := query.Find(&rows).Error; err != nil {
		return nil, s.dbError(err)
	}

	byID := make(map[int64]store.Item, len(rows))
	for _, row := range rows {
		byID[row.ID] = toItem(row)
	}
	return inIDOrder(ids, byID), nil
}

// ListItems 按知识属性和动态元数据筛选，只返回列表所需的摘要。
func (s *Store) ListItems(ctx context.Context, scope store.Scope, input store.ItemQuery) (store.Result[store.ItemSummary], error) {
	var result store.Result[store.ItemSummary]
	limit, after, err := parsePage(input.Page)
	if err != nil {
		return result, err
	}

	db := s.db.WithContext(ctx)
	var rows []itemListRow
	needsSchema := input.Filter != nil || strings.HasPrefix(input.SortBy, "metadata.")
	readPage := func(db *gorm.DB) error {
		query, sortColumn, err := itemListQuery(db, scope, input, needsSchema)
		if err != nil {
			return err
		}
		if input.Page.WithTotal {
			result.Total, err = countBeforeCursor(query)
			if err != nil {
				return err
			}
		}

		query, err = selectItemPage(query, sortColumn, input.Desc, after)
		if err != nil {
			return err
		}
		if err := query.Limit(limit + 1).Find(&rows).Error; err != nil {
			return err
		}
		// 普通查询仅在空页时需要区分知识库不存在和没有匹配的知识。
		if !needsSchema && len(rows) == 0 {
			return knowledgeQuery(db, scope).Select("id").Take(&model.Knowledge{}).Error
		}
		return nil
	}

	if needsSchema || input.Page.WithTotal {
		err = db.Transaction(readPage, pageSnapshot)
	} else {
		err = readPage(db)
	}
	if err != nil {
		return store.Result[store.ItemSummary]{}, s.dbError(err)
	}

	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		result.NextCursor, err = cursor{ID: last.ID, Value: last.SortValue}.encode()
		if err != nil {
			return store.Result[store.ItemSummary]{}, err
		}
	}
	result.Rows = make([]store.ItemSummary, len(rows))
	for i, row := range rows {
		result.Rows[i] = row.summary()
	}
	return result, nil
}

// UpdateItem replaces the editable fields, preserving the parser key when omitted.
func (s *Store) UpdateItem(ctx context.Context, scope store.Scope, itemID int64, spec store.ItemSpec) (*store.Item, error) {
	row := itemFromSpec(spec)
	query := itemQuery(s.db.WithContext(ctx), scope).Where("id = ?", itemID)
	err := writeReturning(query, &row, func(db *gorm.DB) *gorm.DB {
		fields := []string{"ContentType", "Title", "URI", "ContentHash", "UpdatedAt"}
		if spec.ParserKey != "" {
			fields = append(fields, "ParserKey")
		}
		return db.Model(&row).Select(fields).Updates(&row)
	})
	if err != nil {
		return nil, s.dbError(err)
	}
	item := toItem(row)
	return &item, nil
}

// PatchMetadata 只校验本次修改的字段，保留未修改的历史值。
func (s *Store) PatchMetadata(ctx context.Context, scope store.Scope, itemID int64, patch store.MetadataPatch) (*store.Item, error) {
	if len(patch.Set) == 0 && len(patch.Unset) == 0 {
		return s.GetItem(ctx, scope, itemID)
	}

	var row *model.KnowledgeItem
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		knowledge, err := lockKnowledge(tx, scope, "metadata_schema")
		if err != nil {
			return err
		}
		row, err = lockItem(tx, scope, itemID, "metadata")
		if err != nil {
			return err
		}

		if err := applyMetadataPatch(knowledge.MetadataSchema, row.Metadata, patch); err != nil {
			return err
		}

		query := itemsInScope(tx, scope).Where("id = ?", itemID)
		return writeReturning(query, row, func(db *gorm.DB) *gorm.DB {
			return db.Model(row).Select("Metadata", "UpdatedAt").Updates(row)
		})
	})
	if err != nil {
		return nil, s.dbError(err)
	}
	item := toItem(*row)
	return &item, nil
}

func applyMetadataPatch(schema store.MetadataSchema, current store.Metadata, patch store.MetadataPatch) error {
	// 只用本次 Set 涉及的定义做校验，旧值可能已不符合当前字段定义。
	fields := make(store.MetadataSchema, 0, len(patch.Set))
	for _, field := range schema {
		if _, changed := patch.Set[field.Key]; changed {
			fields = append(fields, field)
		}
	}
	changes, err := fields.Normalize(patch.Set, false)
	if err != nil {
		return err
	}

	// 先检查再删除，重复的键也能按原值判断。
	for _, key := range patch.Unset {
		_, set := patch.Set[key]
		field, defined := metadataField(schema, key)
		_, stored := current[key]
		if set || field.Required || (!defined && !stored) {
			return invalid("metadata." + key)
		}
	}

	maps.Copy(current, changes)
	for _, key := range patch.Unset {
		delete(current, key)
	}
	return nil
}

// SetItemStatus 设置知识启停状态，状态不变时跳过写入。
func (s *Store) SetItemStatus(ctx context.Context, scope store.Scope, itemID int64, status string) (*store.Item, error) {
	if !validStatus(status) {
		return nil, invalid("item status")
	}
	var row model.KnowledgeItem
	query := itemQuery(s.db.WithContext(ctx), scope).Where("id = ?", itemID)
	if err := s.updateStatus(query, &row, "status", status); err != nil {
		return nil, err
	}
	item := toItem(row)
	return &item, nil
}

// SetItemProcessStatus 设置待处理或失败状态。仅 ReplaceChunks 能将知识标为就绪。
func (s *Store) SetItemProcessStatus(ctx context.Context, scope store.Scope, itemID int64, status string) (*store.Item, error) {
	if status != store.ProcessStatusPending && status != store.ProcessStatusFailed {
		return nil, invalid("item process status")
	}
	var row model.KnowledgeItem
	query := itemQuery(s.db.WithContext(ctx), scope).Where("id = ?", itemID)
	if err := s.updateStatus(query, &row, "process_status", status); err != nil {
		return nil, err
	}
	item := toItem(row)
	return &item, nil
}

// DeleteItem 软删除指定知识，保留对象引用供后续清理。
func (s *Store) DeleteItem(ctx context.Context, scope store.Scope, itemID int64) error {
	query := itemQuery(s.db.WithContext(ctx), scope).Where("id = ?", itemID)
	result := query.Delete(&model.KnowledgeItem{})
	return s.dbError(checkWrite(result))
}

// 写入时先锁知识库，再锁目标知识，避免并发修改覆盖对方的结果。
func lockItem(tx *gorm.DB, scope store.Scope, itemID int64, column string) (*model.KnowledgeItem, error) {
	var row model.KnowledgeItem
	err := itemsInScope(tx, scope).
		Where("id = ?", itemID).
		Select(column).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Take(&row).Error
	return &row, err
}

func itemFromSpec(spec store.ItemSpec) model.KnowledgeItem {
	return model.KnowledgeItem{
		ContentType: spec.ContentType,
		Title:       spec.Title,
		URI:         spec.URI,
		ContentHash: spec.ContentHash,
		ParserKey:   spec.ParserKey,
	}
}

func toItem(row model.KnowledgeItem) store.Item {
	return store.Item{
		Scope: store.Scope{TenantID: row.TenantID, KnowledgeID: row.KnowledgeID},
		ID:    row.ID,
		ItemSpec: store.ItemSpec{
			ContentType: row.ContentType,
			Title:       row.Title,
			URI:         row.URI,
			ContentHash: row.ContentHash,
			ParserKey:   row.ParserKey,
		},
		Metadata:      row.Metadata,
		Artifacts:     row.Artifacts,
		Status:        row.Status,
		ProcessStatus: row.ProcessStatus,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}
}
