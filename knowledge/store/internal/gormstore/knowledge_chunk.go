package gormstore

import (
	"context"
	"strconv"

	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var chunkOrder = clause.OrderByColumn{Column: clause.Column{Name: "index"}}

func chunksForItem(db *gorm.DB, scope store.Scope, itemID int64) *gorm.DB {
	return db.Model(&model.KnowledgeChunk{}).
		Where("tenant_id = ? AND knowledge_id = ? AND item_id = ?", scope.TenantID, scope.KnowledgeID, itemID)
}

// ReplaceChunks 在同一事务内替换分块、保存产物地址并将知识标为就绪。
func (s *Store) ReplaceChunks(ctx context.Context, scope store.Scope, itemID int64, specs []store.ChunkSpec, artifacts map[string]string) ([]store.Chunk, error) {
	rows, err := s.prepareChunks(ctx, scope, itemID, specs)
	if err != nil {
		return nil, err
	}
	if artifacts == nil {
		artifacts = map[string]string{}
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockKnowledge(tx, scope, "id"); err != nil {
			return err
		}
		item, err := lockItem(tx, scope, itemID, "id")
		if err != nil {
			return err
		}

		if err := chunksForItem(tx, scope, itemID).Delete(&model.KnowledgeChunk{}).Error; err != nil {
			return err
		}

		// 分批限制单条 SQL 的参数数量。回读含引用的字段，避免返回值与调用方共享数据。
		returning := clause.Returning{Columns: []clause.Column{
			{Name: "metadata"}, {Name: "locations"}, {Name: "parent_index"},
		}}
		if err := tx.Clauses(returning).CreateInBatches(&rows, 500).Error; err != nil {
			return err
		}

		if tx.Name() == "mysql" {
			var saved []model.KnowledgeChunk
			if err := chunksForItem(tx, scope, itemID).
				Select("Metadata", "Locations", "ParentIndex").
				Order(chunkOrder).Find(&saved).Error; err != nil {
				return err
			}
			if len(saved) != len(rows) {
				return store.ErrConflict
			}
			for i := range rows {
				stored := saved[rows[i].Index]
				rows[i].Metadata = stored.Metadata
				rows[i].Locations = stored.Locations
				rows[i].ParentIndex = stored.ParentIndex
			}
		}

		item.Artifacts = artifacts
		item.ProcessStatus = store.ProcessStatusReady
		result := itemsInScope(tx, scope).
			Where("id = ?", itemID).
			Select("Artifacts", "ProcessStatus", "UpdatedAt").
			Updates(item)
		// MySQL reports changed rows. The item is already locked and may be unchanged.
		if tx.Name() == "mysql" {
			return result.Error
		}
		return checkWrite(result)
	})
	if err != nil {
		return nil, s.dbError(err)
	}
	return toChunks(rows), nil
}

// 校验和发号放在事务前，缩短目标知识的锁定时间。
func (s *Store) prepareChunks(ctx context.Context, scope store.Scope, itemID int64, specs []store.ChunkSpec) ([]model.KnowledgeChunk, error) {
	if len(specs) == 0 {
		return nil, invalid("empty chunks")
	}
	seen := make([]bool, len(specs))
	rows := make([]model.KnowledgeChunk, len(specs))
	for i, spec := range specs {
		if spec.Status != "" && !validStatus(spec.Status) {
			return nil, invalid("chunk status")
		}
		if spec.Index < 0 || spec.Index >= len(specs) || seen[spec.Index] {
			return nil, invalid("chunk index")
		}
		seen[spec.Index] = true
		if parent := spec.ParentIndex; parent != nil && (*parent < 0 || *parent >= spec.Index) {
			return nil, invalid("parent index")
		}

		id, err := s.nextID(ctx)
		if err != nil {
			return nil, err
		}
		if spec.Metadata == nil {
			spec.Metadata = store.Metadata{}
		}
		locations := append([]location.Span{}, spec.Locations...)
		rows[i] = model.KnowledgeChunk{
			ID:          id,
			TenantID:    scope.TenantID,
			KnowledgeID: scope.KnowledgeID,
			ItemID:      itemID,
			Index:       spec.Index,
			ParentIndex: spec.ParentIndex,
			Type:        spec.Type,
			Content:     spec.Content,
			Locations:   locations,
			Metadata:    spec.Metadata,
			Status:      spec.Status,
		}
	}
	return rows, nil
}

// SetChunkStatus 设置单个分块的启停状态，状态不变时跳过写入。
func (s *Store) SetChunkStatus(ctx context.Context, scope store.Scope, chunkID int64, status string) (*store.Chunk, error) {
	if !validStatus(status) {
		return nil, invalid("chunk status")
	}
	db := s.db.WithContext(ctx)
	query := db.Where("tenant_id = ? AND knowledge_id = ? AND id = ?", scope.TenantID, scope.KnowledgeID, chunkID).
		Where("item_id IN (?)", itemQuery(db, scope).Select("id"))

	var row model.KnowledgeChunk
	if err := s.updateStatus(query, &row, "status", status); err != nil {
		return nil, err
	}
	chunk := toChunk(row)
	return &chunk, nil
}

// VisibleChunks limits retrieval to enabled chunks of ready, enabled items in an active knowledge base.
func VisibleChunks(ctx context.Context, s *Store, scope store.Scope) *gorm.DB {
	return s.db.WithContext(ctx).Model(&model.KnowledgeChunk{}).
		Joins(`JOIN knowledge_item AS item ON item.id = knowledge_chunk.item_id
			AND item.tenant_id = knowledge_chunk.tenant_id
			AND item.knowledge_id = knowledge_chunk.knowledge_id`).
		Joins("JOIN knowledge ON knowledge.id = item.knowledge_id AND knowledge.tenant_id = item.tenant_id").
		Where("knowledge_chunk.tenant_id = ? AND knowledge_chunk.knowledge_id = ?", scope.TenantID, scope.KnowledgeID).
		Where("knowledge.deleted_at IS NULL AND item.deleted_at IS NULL").
		Where("knowledge.status = ?", store.StatusEnabled).
		Where("item.status = ? AND item.process_status = ?", store.StatusEnabled, store.ProcessStatusReady).
		Where("knowledge_chunk.status = ?", store.StatusEnabled)
}

// RankedChunks reads the highest-scoring rows from a visible chunk query selecting score.
func RankedChunks(query *gorm.DB, limit int) ([]store.ChunkHit, error) {
	var rows []struct {
		model.KnowledgeChunk
		Score float64
	}
	err := query.Where("knowledge_chunk.type <> ?", store.ChunkTypeParent).Order("score DESC, knowledge_chunk.id ASC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	hits := make([]store.ChunkHit, len(rows))
	for i, row := range rows {
		hits[i] = store.ChunkHit{Chunk: toChunk(row.KnowledgeChunk), Score: row.Score}
	}
	return hits, nil
}

// GetChunks 按检索命中顺序返回可见分块，排除已删除、停用或未就绪的内容。
func (s *Store) GetChunks(ctx context.Context, scope store.Scope, ids []int64) ([]store.Chunk, error) {
	if len(ids) == 0 {
		return []store.Chunk{}, nil
	}

	var rows []model.KnowledgeChunk
	err := VisibleChunks(ctx, s, scope).Where("knowledge_chunk.id IN ?", ids).Find(&rows).Error
	if err != nil {
		return nil, s.dbError(err)
	}

	byID := make(map[int64]store.Chunk, len(rows))
	for _, row := range rows {
		byID[row.ID] = toChunk(row)
	}
	return inIDOrder(ids, byID), nil
}

// GetChunk returns one stored chunk in the scope, including disabled or unready content.
func (s *Store) GetChunk(ctx context.Context, scope store.Scope, id int64) (*store.Chunk, error) {
	if id <= 0 {
		return nil, store.ErrNotFound
	}
	db := s.db.WithContext(ctx)
	var row model.KnowledgeChunk
	query := db.Model(&model.KnowledgeChunk{}).
		Where("tenant_id = ? AND knowledge_id = ? AND id = ?", scope.TenantID, scope.KnowledgeID, id).
		Where("item_id IN (?)", itemQuery(db, scope).Select("id"))
	if err := query.Take(&row).Error; err != nil {
		return nil, s.dbError(err)
	}
	chunk := toChunk(row)
	return &chunk, nil
}

// QueryChunks returns chunk previews filtered by item and parent position.
func (s *Store) QueryChunks(ctx context.Context, scope store.Scope, query store.ChunkQuery) (store.Result[store.Chunk], error) {
	if query.ParentID < 0 || query.ParentID > 0 && query.RootOnly {
		return store.Result[store.Chunk]{}, invalid("chunk query")
	}
	return s.listChunks(ctx, scope, query)
}

// ListChunks 按序号预览分块，停用或未就绪时也能查看。
func (s *Store) ListChunks(ctx context.Context, scope store.Scope, itemID int64, page store.Page) (store.Result[store.Chunk], error) {
	return s.listChunks(ctx, scope, store.ChunkQuery{ItemID: itemID, Page: page})
}

func (s *Store) listChunks(ctx context.Context, scope store.Scope, input store.ChunkQuery) (store.Result[store.Chunk], error) {
	var result store.Result[store.Chunk]
	limit, after, err := parsePage(input.Page)
	if err != nil {
		return result, err
	}

	var rows []model.KnowledgeChunk
	var firstID int64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 知识不存在时返回 ErrNotFound，尚未分块时首个 ID 为 0。
		item := itemQuery(tx, scope).Where("id = ?", input.ItemID)
		first := chunksForItem(tx, scope, input.ItemID).Select("id").Where(clause.Eq{Column: "index", Value: 0})
		if err := item.Select("COALESCE((?), 0)", first).Row().Scan(&firstID); err != nil {
			return err
		}
		if after.ID != 0 && after.FirstID != firstID {
			return store.ErrConflict
		}

		query := chunksForItem(tx, scope, input.ItemID)
		if input.RootOnly {
			query = query.Where("parent_index IS NULL")
		} else if input.ParentID > 0 {
			var parent model.KnowledgeChunk
			if err := chunksForItem(tx, scope, input.ItemID).Where("id = ?", input.ParentID).Take(&parent).Error; err != nil {
				return err
			}
			query = query.Where("parent_index = ?", parent.Index)
		}
		if input.Page.WithTotal {
			total, err := countBeforeCursor(query)
			if err != nil {
				return err
			}
			result.Total = total
		}
		if after.ID != 0 {
			if after.Value == nil {
				return invalid("cursor")
			}
			query = query.Where(clause.Gt{Column: "index", Value: *after.Value})
		}
		return query.Order(chunkOrder).Limit(limit + 1).Find(&rows).Error
	}, pageSnapshot)
	if err != nil {
		return store.Result[store.Chunk]{}, s.dbError(err)
	}

	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		index := strconv.Itoa(last.Index)
		result.NextCursor, err = cursor{ID: last.ID, Value: &index, FirstID: firstID}.encode()
		if err != nil {
			return store.Result[store.Chunk]{}, err
		}
	}
	result.Rows = toChunks(rows)
	return result, nil
}

func toChunks(rows []model.KnowledgeChunk) []store.Chunk {
	chunks := make([]store.Chunk, len(rows))
	for i := range rows {
		chunks[i] = toChunk(rows[i])
	}
	return chunks
}

func toChunk(row model.KnowledgeChunk) store.Chunk {
	return store.Chunk{
		Scope:  store.Scope{TenantID: row.TenantID, KnowledgeID: row.KnowledgeID},
		ID:     row.ID,
		ItemID: row.ItemID,
		ChunkSpec: store.ChunkSpec{
			Index:       row.Index,
			ParentIndex: row.ParentIndex,
			Type:        row.Type,
			Content:     row.Content,
			Locations:   row.Locations,
			Metadata:    row.Metadata,
			Status:      row.Status,
		},
	}
}

// GetChunkParents returns distinct visible context parents for visible child IDs
// in the same scope and item. A missing or disabled parent is omitted.
func (s *Store) GetChunkParents(ctx context.Context, scope store.Scope, childIDs []int64) ([]store.Chunk, error) {
	if len(childIDs) == 0 {
		return []store.Chunk{}, nil
	}
	var rows []model.KnowledgeChunk
	children := s.db.WithContext(ctx).Table("knowledge_chunk AS child").Select("1").
		Where("child.id IN ? AND child.status = ?", childIDs, store.StatusEnabled).
		Where("child.tenant_id = knowledge_chunk.tenant_id AND child.knowledge_id = knowledge_chunk.knowledge_id").
		Where("child.item_id = knowledge_chunk.item_id AND child.parent_index = ?", clause.Column{Table: "knowledge_chunk", Name: "index"})
	err := VisibleChunks(ctx, s, scope).Where("knowledge_chunk.type = ? AND EXISTS (?)", store.ChunkTypeParent, children).Find(&rows).Error
	if err != nil {
		return nil, s.dbError(err)
	}
	return toChunks(rows), nil
}
