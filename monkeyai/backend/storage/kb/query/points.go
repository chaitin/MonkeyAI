package query

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	kb "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/google/uuid"
	sb "github.com/huandu/go-sqlbuilder"
)

// 只有显式选择外置向量的空实例才创建进度表。点记录不级联删除，主库删除后仍可回收。
func (q *Queries) PreparePoints(ctx context.Context, ns string) error {
	if !q.external || ns == "" || len(ns) > 64 {
		return errors.New("缺少外置索引配置")
	}
	id := "UUID"
	if q.flavor == sb.MySQL {
		id = "CHAR(36)"
	}
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS kb_vector_store (singleton INT PRIMARY KEY,namespace VARCHAR(64) NOT NULL)`,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS kb_vector_history (kb_id %[1]s NOT NULL,model_id %[1]s NOT NULL,dimension INT NOT NULL,generation %[1]s PRIMARY KEY)`, id),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS kb_vector_scopes (kb_id %[1]s PRIMARY KEY,model_id %[1]s NOT NULL,dimension INT NOT NULL,generation %[1]s NOT NULL)`, id),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS kb_vector_points (point_id %[1]s PRIMARY KEY,chunk_id %[1]s NOT NULL UNIQUE,content_version %[1]s NOT NULL,kb_id %[1]s NOT NULL,document_id %[1]s NOT NULL,model_id %[1]s NOT NULL,dimension INT NOT NULL,generation %[1]s NOT NULL,ready BOOLEAN NOT NULL DEFAULT FALSE,attempt INT NOT NULL,job_id %[1]s NOT NULL,updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`, id),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS kb_vector_gc (point_id %[1]s PRIMARY KEY,kb_id %[1]s NOT NULL,model_id %[1]s NOT NULL,dimension INT NOT NULL,generation %[1]s NOT NULL,retired_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`, id),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS kb_vector_batches(job_id %[1]s NOT NULL,document_id %[1]s NOT NULL,revision INT NOT NULL,generation %[1]s NOT NULL,PRIMARY KEY(job_id,document_id))`, id),
	} {
		if _, err := q.exec.Exec(ctx, ddl); err != nil {
			return err
		}
	}
	count, err := one[int64](q.row(ctx, "SELECT COUNT(*) FROM kb_vector_store"))
	if err != nil {
		return err
	}
	if count == 0 {
		n, err := one[int64](q.row(ctx, "SELECT COUNT(*) FROM knowledge_bases"))
		if err != nil {
			return err
		}
		if n != 0 {
			return errors.New("不能为已有知识库切换向量存储")
		}
		if err := q.apply(ctx, "INSERT INTO kb_vector_store VALUES(1,$0)", ns); err != nil {
			return err
		}
	}
	current, err := one[string](q.row(ctx, "SELECT namespace FROM kb_vector_store WHERE singleton=1"))
	if err != nil {
		return err
	}
	if ns != current {
		return errors.New("外置索引命名空间与已安装配置不一致")
	}
	return nil
}
func (q reads) Scope(ctx context.Context, ns, book string) (kb.Scope, error) {
	s := kb.Scope{Namespace: ns, KBID: book}
	err := q.row(ctx, `SELECT v.model_id,v.dimension,v.generation FROM kb_vector_scopes v JOIN knowledge_bases k ON k.id=v.kb_id AND k.embedding_model_id=v.model_id AND k.embedding_dimension=v.dimension JOIN models m ON m.id=v.model_id AND m.enabled AND m.deleted_at IS NULL WHERE v.kb_id=$0 AND k.enabled AND m.kind='embedding' AND m.ownership_type='system' AND `+q.dimension("m.")+`=v.dimension`, book).Scan(&s.ModelID, &s.Dimension, &s.Generation)
	return s, err
}
func (q *Queries) Retire(ctx context.Context, book, doc string) error {
	where := "kb_id=$0"
	args := []any{book}
	if doc != "" {
		where += " AND document_id=$1"
		args = append(args, doc)
	}
	if err := q.apply(ctx, "INSERT INTO kb_vector_gc(point_id,kb_id,model_id,dimension,generation) SELECT point_id,kb_id,model_id,dimension,generation FROM kb_vector_points WHERE "+where, args...); err != nil {
		return err
	}
	if err := q.apply(ctx, "DELETE FROM kb_vector_points WHERE "+where, args...); err != nil {
		return err
	}
	if doc == "" {
		return q.apply(ctx, "DELETE FROM kb_vector_scopes WHERE kb_id=$0", book)
	}
	return nil
}
func (q *Queries) EnsureScope(ctx context.Context, ns, id, model string, dim int) (kb.Scope, error) {
	s := kb.Scope{Namespace: ns, KBID: id, ModelID: model, Dimension: dim}
	if !q.external || ns == "" || model == "" || dim <= 0 {
		return s, errors.New("无有效向量绑定")
	}
	var prev string
	var size int
	rows, err := collect(ctx, q.reads, func(r storage.Row, v *string) error { return r.Scan(v, &prev, &size) }, "SELECT generation,model_id,dimension FROM kb_vector_scopes WHERE kb_id=$0 FOR UPDATE", id)
	if err != nil {
		return s, err
	}
	if len(rows) > 0 {
		if model == prev && size == dim {
			s.Generation = rows[0]
			return s, nil
		}
		if err = q.Retire(ctx, id, ""); err != nil {
			return s, err
		}
	}
	s.Generation = uuid.NewString()
	if err := q.apply(ctx, "INSERT INTO kb_vector_history(kb_id,model_id,dimension,generation) VALUES($0,$1,$2,$3)", id, model, dim, s.Generation); err != nil {
		return s, err
	}
	return s, q.apply(ctx, "INSERT INTO kb_vector_scopes(kb_id,model_id,dimension,generation) VALUES($0,$1,$2,$3)", id, model, dim, s.Generation)
}
func (q reads) Staged(ctx context.Context, job, doc string, rev int32) (bool, error) {
	return one[bool](q.row(ctx, `SELECT EXISTS(SELECT 1 FROM kb_vector_batches b JOIN knowledge_base_documents d ON d.id=b.document_id JOIN kb_vector_scopes s ON s.kb_id=d.kb_id AND s.generation=b.generation WHERE b.job_id=$0 AND b.document_id=$1 AND b.revision=$2 AND d.revision=b.revision)`, job, doc, rev))
}
func (q *Queries) StagePoints(ctx context.Context, s kb.Scope, doc string, rev int32, a kb.Attempt) error {
	if err := q.apply(ctx, "UPDATE knowledge_base_documents SET status='learning',chunk_count=(SELECT COUNT(*) FROM knowledge_base_chunks WHERE document_id=$0 AND kb_id=$1),error_message=NULL,learned_at=COALESCE(learned_at,CURRENT_TIMESTAMP),updated_at=CURRENT_TIMESTAMP WHERE id=$0 AND kb_id=$1 AND revision=$2", doc, s.KBID, rev); err != nil {
		return err
	}
	if err := q.apply(ctx, "DELETE FROM kb_vector_batches WHERE document_id=$0", doc); err != nil {
		return err
	}
	if err := q.apply(ctx, "INSERT INTO kb_vector_batches(job_id,document_id,revision,generation) VALUES($0,$1,$2,$3)", a.ID, doc, rev, s.Generation); err != nil {
		return err
	}
	generate := "gen_random_uuid()"
	if q.flavor == sb.MySQL {
		generate = "UUID()"
	}
	return q.apply(ctx, `INSERT INTO kb_vector_points(point_id,chunk_id,content_version,kb_id,document_id,model_id,dimension,generation,attempt,job_id)
 SELECT `+generate+`,c.id,c.id,c.kb_id,c.document_id,$2,$3,$4,$5,$6 FROM knowledge_base_chunks c LEFT JOIN kb_vector_points p ON p.chunk_id=c.id
 WHERE c.kb_id=$0 AND c.document_id=$1 AND p.chunk_id IS NULL`, s.KBID, doc, s.ModelID, s.Dimension, s.Generation, a.Attempts, a.ID)
}
func (q reads) Pending(ctx context.Context, s kb.Scope, doc string) ([]kb.PendingPoint, error) {
	return collect(ctx, q, func(r storage.Row, p *kb.PendingPoint) error {
		return r.Scan(&p.ID, &p.ChunkID, &p.Version, &p.FileType, &p.Content, &p.JobID, &p.Attempt)
	}, `SELECT p.point_id,p.chunk_id,p.content_version,COALESCE(d.file_type,''),c.content,p.job_id,p.attempt FROM kb_vector_points p JOIN knowledge_base_chunks c ON c.id=p.chunk_id AND c.kb_id=p.kb_id AND c.document_id=p.document_id JOIN knowledge_base_documents d ON d.id=p.document_id WHERE p.kb_id=$0 AND p.document_id=$1 AND p.generation=$2 AND p.model_id=$3 AND NOT p.ready ORDER BY c.chunk_index,c.id LIMIT 32`, s.KBID, doc, s.Generation, s.ModelID)
}
func (q *Queries) CheckBatch(ctx context.Context, s kb.Scope, doc string, rev int32, a kb.Attempt) error {
	k, err := q.LockResourceState(ctx, s.KBID)
	if err != nil {
		return err
	}
	if !k.Enabled || k.EmbeddingModelID == nil || *k.EmbeddingModelID != s.ModelID || k.EmbeddingDimension == nil || int(*k.EmbeddingDimension) != s.Dimension {
		return kb.ErrStale
	}
	d, err := q.LockDocumentState(ctx, s.KBID, doc)
	if err != nil {
		return err
	}
	if d.Revision != rev {
		return kb.ErrStale
	}
	status, err := q.GetKbLearningJobStatus(ctx, a)
	if err != nil {
		return err
	}
	if status != "running" {
		return kb.ErrStale
	}
	current, err := q.Scope(ctx, s.Namespace, s.KBID)
	if err != nil {
		return err
	}
	if current != s {
		return kb.ErrStale
	}
	ok, err := q.Staged(ctx, a.ID, doc, rev)
	if err != nil {
		return err
	}
	if !ok {
		return kb.ErrStale
	}
	return nil
}
func (q *Queries) RotatePoint(ctx context.Context, s kb.Scope, p kb.PendingPoint, a kb.Attempt, next string) error {
	if err := q.apply(ctx, "INSERT INTO kb_vector_gc(point_id,kb_id,model_id,dimension,generation) VALUES($0,$1,$2,$3,$4)", p.ID, s.KBID, s.ModelID, s.Dimension, s.Generation); err != nil {
		return err
	}
	n, err := q.change(ctx, `UPDATE kb_vector_points SET point_id=$0,job_id=$1,attempt=$2,updated_at=CURRENT_TIMESTAMP WHERE point_id=$3 AND chunk_id=$4 AND generation=$5 AND NOT ready`, next, a.ID, a.Attempts, p.ID, p.ChunkID, s.Generation)
	if err != nil {
		return err
	}
	if n != 1 {
		return kb.ErrStale
	}
	return nil
}
func (q *Queries) ConfirmPoints(ctx context.Context, s kb.Scope, doc string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	b := q.flavor.NewUpdateBuilder().Update("kb_vector_points")
	b.Set("ready=TRUE", "updated_at=CURRENT_TIMESTAMP").Where(b.Equal("kb_id", s.KBID), b.Equal("document_id", doc), b.Equal("generation", s.Generation), b.Equal("model_id", s.ModelID), b.In("point_id", sb.Flatten(ids)...), "NOT ready", "content_version=chunk_id", "EXISTS(SELECT 1 FROM knowledge_base_chunks c WHERE c.id=kb_vector_points.chunk_id AND c.document_id=kb_vector_points.document_id AND c.kb_id=kb_vector_points.kb_id)")
	stmt, args := b.Build()
	n, err := q.exec.Exec(ctx, stmt, args...)
	if err != nil {
		return err
	}
	if n != int64(len(ids)) {
		return kb.ErrStale
	}
	return nil
}
func (q *Queries) FinishBatch(ctx context.Context, doc string, a kb.Attempt, failed bool) error {
	if failed {
		if err := q.AdvanceKbLearningJobRevision(ctx, a); err != nil {
			return err
		}
		return q.apply(ctx, "UPDATE kb_vector_batches SET revision=(SELECT revision FROM knowledge_base_documents WHERE id=$1) WHERE job_id=$0 AND document_id=$1", a.ID, doc)
	}
	return q.apply(ctx, "DELETE FROM kb_vector_batches WHERE job_id=$0 AND document_id=$1", a.ID, doc)
}
func (q reads) Garbage(ctx context.Context, ns string) ([]kb.Garbage, error) {
	return collect(ctx, q, func(r storage.Row, g *kb.Garbage) error {
		g.Scope.Namespace = ns
		return r.Scan(&g.ID, &g.Scope.KBID, &g.Scope.ModelID, &g.Scope.Dimension, &g.Scope.Generation)
	}, `SELECT point_id,kb_id,model_id,dimension,generation FROM kb_vector_gc WHERE retired_at<$0 UNION ALL SELECT p.point_id,p.kb_id,p.model_id,p.dimension,p.generation FROM kb_vector_points p LEFT JOIN knowledge_base_chunks c ON c.id=p.chunk_id WHERE c.id IS NULL AND p.updated_at<$0 LIMIT 128`, time.Now().UTC().Add(-10*time.Minute))
}
func (q *Queries) ForgetPoint(ctx context.Context, id string) error {
	if err := q.apply(ctx, "DELETE FROM kb_vector_gc WHERE point_id=$0", id); err != nil {
		return err
	}
	return q.apply(ctx, "DELETE FROM kb_vector_points WHERE point_id=$0 AND NOT EXISTS(SELECT 1 FROM knowledge_base_chunks c WHERE c.id=kb_vector_points.chunk_id)", id)
}

func (q *Queries) CompleteBatch(ctx context.Context, b kb.Batch, failed bool) error {
	n, err := one[int32](q.row(ctx, "SELECT COUNT(*) FROM knowledge_base_chunks WHERE kb_id=$0 AND document_id=$1", b.Scope.KBID, b.Document))
	if err != nil {
		return err
	}
	if n == 0 {
		return kb.ErrStale
	}
	if failed {
		message := "向量索引尚未确认"
		if err = q.MarkKbDocumentVectorFailed(ctx, kb.LearningError{ID: b.Document, ChunkCount: n, ErrorMessage: &message}); err != nil {
			return err
		}
	} else {
		confirmed, err := one[int32](q.row(ctx, `SELECT COUNT(*) FROM kb_vector_points p JOIN knowledge_base_chunks c ON c.id=p.chunk_id AND c.document_id=p.document_id AND c.kb_id=p.kb_id WHERE p.kb_id=$0 AND p.document_id=$1 AND p.generation=$2 AND p.content_version=c.id AND p.ready`, b.Scope.KBID, b.Document, b.Scope.Generation))
		if err != nil {
			return err
		}
		if n != confirmed {
			return kb.ErrStale
		}
		if err = q.FinishKbDocumentVectorLearning(ctx, b.Document); err != nil {
			return err
		}
	}
	if err = q.FinishBatch(ctx, b.Document, b.Attempt, failed); err != nil {
		return err
	}
	_, err = q.GetKbLearningJobStatus(ctx, b.Attempt)
	return err
}
func (q reads) History(ctx context.Context, ns string) ([]kb.Scope, error) {
	return collect(ctx, q, func(row storage.Row, s *kb.Scope) error {
		s.Namespace = ns
		return row.Scan(&s.KBID, &s.ModelID, &s.Dimension, &s.Generation)
	}, "SELECT kb_id,model_id,dimension,generation FROM kb_vector_history ORDER BY generation")
}
func (q reads) Orphans(ctx context.Context, s kb.Scope, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	b := q.flavor.NewSelectBuilder().Select("point_id").From("kb_vector_points")
	b.Where(b.Equal("kb_id", s.KBID), b.Equal("generation", s.Generation), b.In("point_id", sb.Flatten(ids)...))
	stmt, args := b.Build()
	live := map[string]bool{}
	if err := q.scanRows(ctx, stmt, args, func(r storage.Row) error {
		var id string
		if err := r.Scan(&id); err != nil {
			return err
		}
		live[id] = true
		return nil
	}); err != nil {
		return nil, err
	}
	// 存在清理记录的点由延迟队列处理，不能被主动枚举提前移除。
	g := q.flavor.NewSelectBuilder().Select("point_id").From("kb_vector_gc")
	g.Where(g.In("point_id", sb.Flatten(ids)...))
	stmt, args = g.Build()
	if err := q.scanRows(ctx, stmt, args, func(r storage.Row) error {
		var id string
		if err := r.Scan(&id); err != nil {
			return err
		}
		live[id] = true
		return nil
	}); err != nil {
		return nil, err
	}
	var stale []string
	for _, id := range ids {
		if !live[id] {
			stale = append(stale, id)
		}
	}
	return stale, nil
}
func (q reads) ActiveScopes(ctx context.Context, ns string) ([]kb.Scope, error) {
	return collect(ctx, q, func(r storage.Row, s *kb.Scope) error {
		s.Namespace = ns
		return r.Scan(&s.KBID, &s.ModelID, &s.Dimension, &s.Generation)
	}, "SELECT kb_id,model_id,dimension,generation FROM kb_vector_scopes ORDER BY kb_id")
}
func (q *Queries) Prune(ctx context.Context) error {
	if err := q.apply(ctx, "DELETE FROM kb_vector_batches WHERE NOT EXISTS(SELECT 1 FROM knowledge_base_learning_jobs j WHERE j.id=kb_vector_batches.job_id AND j.status IN ('running','pending'))"); err != nil {
		return err
	}
	return q.apply(ctx, "DELETE FROM kb_vector_scopes WHERE NOT EXISTS(SELECT 1 FROM knowledge_bases k WHERE k.id=kb_vector_scopes.kb_id)")
}
