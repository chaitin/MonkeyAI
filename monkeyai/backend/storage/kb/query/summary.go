package query

import (
	"context"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	kb "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
	"slices"
)

func (q reads) Summaries(ctx context.Context, ids []string) (map[string]kb.IndexCounts, error) {
	out := make(map[string]kb.IndexCounts, len(ids))
	for _, id := range ids {
		out[id] = kb.IndexCounts{Jobs: map[string]map[string]int64{}}
	}
	for part := range slices.Chunk(ids, 512) {
		b := q.flavor.NewSelectBuilder().Select("kb_id", "COUNT(*)", "COUNT(CASE WHEN status='learned' THEN 1 END)", "COUNT(CASE WHEN chunk_count>0 THEN 1 END)").From("knowledge_base_documents")
		b.Where(b.In("kb_id", sb.Flatten(part)...), "node_type='document'").GroupBy("kb_id")
		stmt, args := b.Build()
		err := q.scanRows(ctx, stmt, args, func(row storage.Row) error {
			var id string
			var counts kb.IndexCounts
			if err := row.Scan(&id, &counts.Total, &counts.Learned, &counts.Indexed); err != nil {
				return err
			}
			counts.Jobs = out[id].Jobs
			out[id] = counts
			return nil
		})
		if err != nil {
			return nil, err
		}
		// 失败按当前文档计数，历史失败任务不重复累加。
		jobs := q.flavor.NewSelectBuilder().Select("kb_id", "operation", "status").From("knowledge_base_learning_jobs")
		jobs.Where(jobs.In("kb_id", sb.Flatten(part)...), "status<>'failed'")
		match := "j.kb_id=d.kb_id AND (j.document_id=d.id OR j.document_id IS NULL)"
		failed := q.flavor.NewSelectBuilder().Select("d.kb_id", "COALESCE((SELECT j.operation FROM knowledge_base_learning_jobs j WHERE "+match+" ORDER BY j.created_at DESC,j.id DESC LIMIT 1),'learn') AS operation", "'failed' AS status").From("knowledge_base_documents d")
		failed.Where(failed.In("d.kb_id", sb.Flatten(part)...), "d.node_type='document'", "d.status='failed'", "NOT EXISTS (SELECT 1 FROM knowledge_base_learning_jobs j WHERE "+match+" AND j.status IN ('pending','running'))")
		stmt, args = sb.Build("SELECT kb_id,operation,status,COUNT(*) FROM ($0 UNION ALL $1) current_summary GROUP BY kb_id,operation,status", jobs, failed).BuildWithFlavor(q.flavor)
		err = q.scanRows(ctx, stmt, args, func(row storage.Row) error {
			var id, op, status string
			var n int64
			if err := row.Scan(&id, &op, &status, &n); err != nil {
				return err
			}
			m := out[id].Jobs
			if m[op] == nil {
				m[op] = map[string]int64{}
			}
			m[op][status] = n
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (q reads) scanRows(ctx context.Context, stmt string, args []any, scan func(storage.Row) error) error {
	rows, err := q.db.Query(ctx, stmt, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
