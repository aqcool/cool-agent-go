package clickhouse

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

// UpdateByFilter partially updates documents selected by DocumentIDs and/or a
// FilterCondition. It reads the matching rows once, applies the field updates in
// memory, and rewrites every updated version with a single batch INSERT.
//
// The returned count is the number of documents rewritten. All matches are
// collected before anything is written, and the rewrite is one INSERT, so the
// count is either the full number of matches on success or 0 together with an
// error; the operation is not divided into per-document commits. That guarantee
// covers the INSERT statement, not the table state a concurrent reader sees:
// ReplacingMergeTree collapses the superseded versions in the background.
//
// Resource use is bounded by WithMaxUpdateRecords (default 1000). A wider match
// is rejected before any write instead of growing the buffered records, the
// statement text, and the argument list without limit.
// 按标识或过滤条件局部更新文档。一次读出匹配行，在内存中修改后一次批量插入；成功返回全部重写数，失败返回零和错误，不逐篇提交。此保证仅针对插入语句，旧版本由引擎后台合并，并发读取可能看见旧数据。默认最多 1000 条，超限写入前拒绝。
func (vs *VectorStore) UpdateByFilter(ctx context.Context, opts ...vectorstore.UpdateByFilterOption) (int64, error) {
	cfg, err := vectorstore.ApplyUpdateByFilterOptions(opts...)
	if err != nil {
		return 0, err
	}

	where, err := vs.buildUpdatePredicate(cfg.DocumentIDs, cfg.FilterCondition)
	if err != nil {
		return 0, err
	}
	if where.empty() {
		return 0, errors.New("clickhouse: UpdateByFilter requires DocumentIDs or FilterCondition")
	}
	whereSQL, args := where.whereClause()

	// Read the full matching rows instead of only their IDs: each document is
	// needed to build its new version, and a single query avoids the 1+3N round
	// trips of reading and re-reading one document at a time.
	// 一次读取完整匹配行以构建新版本，避免逐篇反复读取产生 1+3N 次往返。
	sql := fmt.Sprintf("%s%s", vs.buildSelectSQL(), whereSQL)
	rows, err := vs.client.Query(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("clickhouse: update by filter: %w", err)
	}
	defer rows.Close()

	now := time.Now()
	var batchArgs []any
	var count int
	for rows.Next() {
		current, err := vs.scanRow(rows, nil)
		if err != nil {
			return 0, err
		}
		if current == nil {
			continue
		}
		doc, embedding, err := vs.rowToDoc(current)
		if err != nil {
			return 0, err
		}
		newDoc, newEmbedding, err := applyUpdatesToDoc(doc, embedding, cfg.Updates)
		if err != nil {
			return 0, err
		}
		// Same dimension invariant as Add and Update. Without it a short vector
		// would be persisted here and only fail later, inside a similarity
		// query, where one bad row aborts the whole result set.
		// 与新增和更新保持相同维度约束，避免一个错误向量导致后续整次相似度查询失败。
		if err := vs.validateEmbedding(newEmbedding); err != nil {
			return 0, fmt.Errorf("clickhouse: update by filter: %w", err)
		}
		newRow, err := vs.docToRow(newDoc, newEmbedding, now)
		if err != nil {
			return 0, err
		}
		// Preserve the original creation time, as Update does.
		// 与单条更新一样保留原创建时间。
		if !current.createdAt.IsZero() {
			newRow.createdAt = current.createdAt
		}
		insertArgs, err := vs.insertArgs(newRow)
		if err != nil {
			return 0, err
		}
		batchArgs = append(batchArgs, insertArgs...)
		count++
		// Stop as soon as the match set is known to exceed the bound, before
		// buffering another record: the whole batch is held in memory until the
		// INSERT, so an unbounded filter would grow it without limit.
		// 确认超限立即停止，不再缓冲下一行，避免整批数据在插入前无限增长。
		if vs.option.maxUpdateRecords > 0 && count > vs.option.maxUpdateRecords {
			return 0, fmt.Errorf(
				"clickhouse: update by filter: more than %d records match; narrow the filter or raise the bound with WithMaxUpdateRecords",
				vs.option.maxUpdateRecords)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("clickhouse: update by filter: %w", err)
	}
	if count == 0 {
		return 0, nil
	}

	if err := vs.client.Exec(ctx, vs.buildInsertSQLRows(count), batchArgs...); err != nil {
		return 0, fmt.Errorf("clickhouse: update by filter: %w", err)
	}
	return int64(count), nil
}

// buildUpdatePredicate builds the predicate selecting the rows an update by
// filter touches, from IDs and/or a filter condition.
// 按标识或过滤条件构建选择待更新行的谓词。
func (vs *VectorStore) buildUpdatePredicate(
	ids []string,
	cond *searchfilter.UniversalFilterCondition,
) (predicate, error) {
	expr, err := buildFilterExpr(cond, vs.allowedFilterFields())
	if err != nil {
		return predicate{}, err
	}
	return vs.idPredicate(ids).and(literalPredicate(expr)), nil
}

// applyUpdatesToDoc applies the UpdateByFilterConfig.Updates map to a document.
//
// Field mappings:
//   - name      -> doc.Name
//   - content   -> doc.Content
//   - embedding -> the returned embedding (value must be []float64)
//   - metadata.X -> doc.Metadata[X]
//
// 将更新映射应用到文档：名称和内容写入对应字段，向量须为双精度切片并单独返回，metadata.X 更新相应元数据键。
func applyUpdatesToDoc(doc *document.Document, embedding []float64, updates map[string]any) (*document.Document, []float64, error) {
	newDoc := doc.Clone()
	if newDoc.Metadata == nil {
		newDoc.Metadata = map[string]any{}
	}
	newEmbedding := embedding
	for key, val := range updates {
		switch {
		case key == "name":
			s, ok := val.(string)
			if !ok {
				return nil, nil, fmt.Errorf("clickhouse: updates[name] must be string, got %T", val)
			}
			newDoc.Name = s
		case key == "content":
			s, ok := val.(string)
			if !ok {
				return nil, nil, fmt.Errorf("clickhouse: updates[content] must be string, got %T", val)
			}
			newDoc.Content = s
		case key == "embedding":
			emb, ok := val.([]float64)
			if !ok {
				return nil, nil, fmt.Errorf("clickhouse: updates[embedding] must be []float64, got %T", val)
			}
			newEmbedding = emb
		case strings.HasPrefix(key, "metadata."):
			mdKey := key[len("metadata."):]
			if mdKey == "" {
				return nil, nil, fmt.Errorf("clickhouse: updates key %q is invalid (empty metadata key)", key)
			}
			newDoc.Metadata[mdKey] = val
		default:
			return nil, nil, fmt.Errorf(
				"clickhouse: updates key %q is not supported (allowed: name/content/embedding/metadata.*)", key)
		}
	}
	return newDoc, newEmbedding, nil
}
