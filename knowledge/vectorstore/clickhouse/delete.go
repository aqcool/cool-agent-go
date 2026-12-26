package clickhouse

import (
	"context"
	"errors"
	"fmt"

	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

// DeleteByFilter deletes documents according to the supplied options.
// 按给定选项删除文档。
func (vs *VectorStore) DeleteByFilter(ctx context.Context, opts ...vectorstore.DeleteOption) error {
	cfg := vectorstore.ApplyDeleteOptions(opts...)
	if cfg.DeleteAll {
		if len(cfg.DocumentIDs) > 0 || len(cfg.Filter) > 0 {
			return errors.New(
				"clickhouse: WithDeleteAll cannot be combined with WithDeleteDocumentIDs or WithDeleteFilter")
		}
		return vs.deleteAll(ctx)
	}
	if len(cfg.DocumentIDs) == 0 && len(cfg.Filter) == 0 {
		return errors.New("clickhouse: DeleteByFilter requires DocumentIDs, Filter, or DeleteAll")
	}
	where, err := vs.buildDeletePredicate(cfg.DocumentIDs, cfg.Filter)
	if err != nil {
		return err
	}
	whereSQL, args := where.whereClause()
	sql := fmt.Sprintf("ALTER TABLE %s DELETE%s", vs.option.tableName, whereSQL)
	// Match Delete: wait for the mutation unless the caller opted out, so the
	// deleted rows are gone by the time this returns nil.
	// 与单条删除一致，除非显式关闭同步，否则等待变更完成，确保成功返回时记录已删除。
	if err := vs.client.Exec(vs.mutationContext(ctx), sql, args...); err != nil {
		return fmt.Errorf("clickhouse: delete by filter: %w", err)
	}
	return nil
}

// buildDeletePredicate builds the predicate selecting the rows a delete or a
// metadata query touches, from IDs and/or a metadata filter.
// 根据标识或元数据过滤器构建删除和元数据查询所用的行选择谓词。
func (vs *VectorStore) buildDeletePredicate(ids []string, filter map[string]any) (predicate, error) {
	md, err := vs.metadataMapToExpr(filter)
	if err != nil {
		return predicate{}, err
	}
	return vs.idPredicate(ids).and(md), nil
}

// deleteAll clears the whole table. It is destructive; callers opt in per
// operation through vectorstore.WithDeleteAll(true), matching the other vector
// store implementations.
// 清空整表，属于破坏性操作；与其他存储一致，调用方须逐次显式开启全部删除。
func (vs *VectorStore) deleteAll(ctx context.Context) error {
	// ClickHouse has no TRUNCATE; use a broad ALTER TABLE DELETE mutation.
	// 此处使用覆盖全表的删除变更清空数据。
	sql := fmt.Sprintf("ALTER TABLE %s DELETE WHERE 1", vs.option.tableName)
	if err := vs.client.Exec(vs.mutationContext(ctx), sql); err != nil {
		return fmt.Errorf("clickhouse: delete all: %w", err)
	}
	return nil
}
