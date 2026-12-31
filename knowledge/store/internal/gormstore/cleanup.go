package gormstore

import (
	"context"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/model"
	"gorm.io/gorm"
)

var _ store.Cleaner = (*Store)(nil)

// PurgeDeleted releases one deleted item at a time. External I/O runs outside
// the transaction, leaving the item and its replay data intact on failure.
func (s *Store) PurgeDeleted(ctx context.Context, scope store.Scope, itemID int64, release func(context.Context, store.Item, []store.Chunk) error) error {
	if scope.KnowledgeID <= 0 || itemID < 0 || release == nil {
		return store.ErrInvalid
	}
	db := s.db.WithContext(ctx)
	target := func(db *gorm.DB) *gorm.DB {
		items := itemsInScope(db, scope).Unscoped()
		if itemID != 0 {
			return items.Where("id = ? AND deleted_at IS NOT NULL", itemID)
		}
		deleted := knowledgeQuery(db, scope).Unscoped().Select("1").Where("deleted_at IS NOT NULL")
		return items.Where("EXISTS (?)", deleted)
	}
	for {
		var row model.KnowledgeItem
		result := target(db).Order("id").Limit(1).Find(&row)
		if result.Error != nil || result.RowsAffected == 0 {
			return s.dbError(result.Error)
		}
		var chunks []model.KnowledgeChunk
		if err := chunksForItem(db, scope, row.ID).Order(chunkOrder).Find(&chunks).Error; err != nil {
			return s.dbError(err)
		}
		if err := release(ctx, toItem(row), toChunks(chunks)); err != nil {
			return err
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := chunksForItem(tx, scope, row.ID).Delete(&model.KnowledgeChunk{}).Error; err != nil {
				return err
			}
			return target(tx).Where("id = ?", row.ID).Delete(&model.KnowledgeItem{}).Error
		})
		if err != nil || itemID != 0 {
			return s.dbError(err)
		}
	}
}
