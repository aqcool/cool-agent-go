package gormstore

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/store/model"
	"gorm.io/gorm"
)

// IN 查询不保证顺序。按输入顺序取回命中记录，重复的 ID 只返回一次。
func inIDOrder[T any](ids []int64, byID map[int64]T) []T {
	rows := make([]T, 0, len(byID))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			rows = append(rows, row)
			delete(byID, id)
		}
	}
	return rows
}

type cursor struct {
	ID      int64   `desc:"上一页末条记录的ID"`
	Value   *string `json:",omitempty" desc:"上一页末条记录的排序值"`
	FirstID int64   `json:",omitempty" desc:"首个分块ID"`
}

func (c cursor) encode() (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func parsePage(page store.Page) (int, cursor, error) {
	limit := page.Limit
	if limit == 0 {
		limit = 50
	}
	// 查询多取一条判断是否还有下一页，避免 limit + 1 溢出。
	if limit < 0 || limit == math.MaxInt {
		return 0, cursor{}, invalid("page limit")
	}

	var after cursor
	if page.Cursor != "" {
		data, err := base64.RawURLEncoding.DecodeString(page.Cursor)
		if err != nil || json.Unmarshal(data, &after) != nil || after.ID <= 0 {
			return 0, cursor{}, invalid("cursor")
		}
	}
	return limit, after, nil
}

// 统计总数、读取字段定义或校验分块是否替换时，同一页的查询共享快照。
var pageSnapshot = &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead}

// 查询总数时复制当前查询，避免 Count 影响后续分页条件。
func countBeforeCursor(query *gorm.DB) (*int64, error) {
	var total int64
	err := query.Session(&gorm.Session{}).Count(&total).Error
	return &total, err
}

// 游标使用数据库实际排序值。字段改类型后，旧值在 SQL 中可能已经按 NULL 排序。
type itemListRow struct {
	ID            int64          `gorm:"column:id" desc:"知识ID"`
	Title         string         `gorm:"column:title" desc:"知识标题"`
	ContentType   string         `gorm:"column:content_type" desc:"原始资源内容类型"`
	Status        string         `gorm:"column:status" desc:"知识启停状态"`
	ProcessStatus string         `gorm:"column:process_status" desc:"知识处理状态"`
	Metadata      store.Metadata `gorm:"column:metadata;serializer:knowledge_json" desc:"知识动态元数据"`
	UpdatedAt     time.Time      `gorm:"column:updated_at" desc:"更新时间"`
	SortValue     *string        `gorm:"column:sort_value" desc:"数据库实际排序值"`
}

func (row itemListRow) summary() store.ItemSummary {
	return store.ItemSummary{
		ID:            row.ID,
		Title:         row.Title,
		ContentType:   row.ContentType,
		Status:        row.Status,
		ProcessStatus: row.ProcessStatus,
		Metadata:      row.Metadata,
		UpdatedAt:     row.UpdatedAt,
	}
}

// 先确定筛选范围和排序列，统计总数后再应用游标。
func itemListQuery(db *gorm.DB, scope store.Scope, input store.ItemQuery, needsSchema bool) (*gorm.DB, string, error) {
	var knowledge model.Knowledge
	var query *gorm.DB
	if needsSchema {
		if err := knowledgeQuery(db, scope).Select("metadata_schema").Take(&knowledge).Error; err != nil {
			return nil, "", err
		}
		query = itemsInScope(db, scope)
	} else {
		query = itemQuery(db, scope)
	}

	query, err := filterItems(query, input, knowledge.MetadataSchema)
	if err != nil {
		return nil, "", err
	}
	sortColumn, err := dialect(db.Name()).itemSortColumn(knowledge.MetadataSchema, input.SortBy)
	return query, sortColumn, err
}

func filterItems(query *gorm.DB, input store.ItemQuery, schema store.MetadataSchema) (*gorm.DB, error) {
	if input.ContentType != "" {
		query = query.Where("content_type = ?", input.ContentType)
	}
	if input.Status != "" {
		query = query.Where("status = ?", input.Status)
	}
	if input.ProcessStatus != "" {
		query = query.Where("process_status = ?", input.ProcessStatus)
	}
	if input.Filter != nil {
		condition, err := dialect(query.Name()).metadataFilter(schema, input.Filter, 0)
		if err != nil {
			return nil, err
		}
		query = query.Where(condition.sql, condition.args...)
	}
	return query, nil
}

// 排序表达式只允许固定列和知识库中声明可排序的单值字段。
func (d dialect) itemSortColumn(schema store.MetadataSchema, name string) (string, error) {
	switch name {
	case "", "id":
		return "id", nil
	case "updated_at":
		return "updated_at", nil
	}

	key, prefixed := strings.CutPrefix(name, "metadata.")
	field, found := metadataField(schema, key)
	if !prefixed || !found || !field.Sortable || field.Multiple {
		return "", invalid("sort field")
	}
	return d.metadataScalarSQL(field), nil
}

// 选择摘要列并按游标继续查询，column 只能来自 itemSortColumn。
func selectItemPage(query *gorm.DB, column string, descending bool, after cursor) (*gorm.DB, error) {
	const columns = "id, title, content_type, status, process_status, metadata, updated_at"
	direction, comparison := " ASC", " > "
	if descending {
		direction, comparison = " DESC", " < "
	}

	if column == "id" {
		if after.ID != 0 {
			query = query.Where("id"+comparison+"?", after.ID)
		}
		return query.Select(columns).Order("id" + direction), nil
	}

	// 时间或元数据值相同时，按 ID 确定先后。只有元数据允许空值。
	value, bind := "("+column+")::text", "?"
	order := column + direction
	nullable := column != "updated_at"
	if query.Name() == "mysql" {
		value = "CAST(" + column + " AS CHAR CHARACTER SET utf8mb4)"
		if nullable {
			order = "(" + column + ") IS NULL, " + order
			bind = "CAST(? AS JSON)"
		}
	} else if nullable {
		order += " NULLS LAST"
	}
	query = query.Select(columns + ", " + value + " AS sort_value").Order(order + ", id" + direction)
	if after.ID == 0 {
		return query, nil
	}
	if after.Value == nil {
		if !nullable {
			return nil, invalid("cursor")
		}
		return query.Where(column+" IS NULL AND id"+comparison+"?", after.ID), nil
	}

	if query.Name() == "mysql" && column == "updated_at" {
		// MySQL range scans need the two cursor columns spelled out separately.
		condition := "(updated_at" + comparison + "? OR (updated_at = ? AND id" + comparison + "?))"
		return query.Where(condition, *after.Value, *after.Value, after.ID), nil
	}

	// 元组比较会跳过 NULL，尚未翻到空值时也要将它们保留在结果末尾。
	condition := "(" + column + ", id)" + comparison + "(" + bind + ", ?)"
	if nullable {
		condition = "(" + condition + " OR " + column + " IS NULL)"
	}
	return query.Where(condition, *after.Value, after.ID), nil
}
