package query

import (
	"context"
	kb "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

func (q *Queries) SetKbDocumentLearning(ctx context.Context, id string) error {
	return q.apply(ctx, "UPDATE knowledge_base_documents SET status='learning',error_message=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$0", id)
}
func (q *Queries) stageDocument(ctx context.Context, id, fields string) (int32, error) {
	stmt := "UPDATE knowledge_base_documents SET " + fields + ",error_message=NULL,revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE id=$0"
	if q.flavor == sb.PostgreSQL {
		return one[int32](q.row(ctx, stmt+" RETURNING revision", id))
	}
	if err := q.apply(ctx, stmt, id); err != nil {
		return 0, err
	}
	return one[int32](q.row(ctx, "SELECT revision FROM knowledge_base_documents WHERE id=$0 FOR UPDATE", id))
}
func (q *Queries) SetKbDocumentPending(ctx context.Context, id string) (int32, error) {
	return q.stageDocument(ctx, id, "status='pending',chunk_count=0,learned_at=NULL")
}
func (q *Queries) SetKbDocumentVectorLearning(ctx context.Context, id string) (int32, error) {
	return q.stageDocument(ctx, id, "status='learning'")
}
func (q *Queries) FinishKbDocumentLearning(ctx context.Context, a kb.Learned) error {
	return q.apply(ctx, `UPDATE knowledge_base_documents SET status='learned',error_message=NULL,chunk_count=$0,learned_at=CURRENT_TIMESTAMP,revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, a.ChunkCount, a.ID)
}
func (q *Queries) FinishKbDocumentVectorLearning(ctx context.Context, id string) error {
	return q.apply(ctx, `UPDATE knowledge_base_documents SET status='learned',error_message=NULL,learned_at=COALESCE(learned_at,CURRENT_TIMESTAMP),revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE id=$0`, id)
}
func (q *Queries) MarkKbDocumentFailed(ctx context.Context, a kb.LearningError) error {
	return q.apply(ctx, `UPDATE knowledge_base_documents SET status='failed',error_message=$0,chunk_count=0,learned_at=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, a.ErrorMessage, a.ID)
}
func (q *Queries) MarkKbDocumentVectorFailed(ctx context.Context, a kb.LearningError) error {
	return q.apply(ctx, `UPDATE knowledge_base_documents SET status='failed',error_message=$0,chunk_count=$1,learned_at=COALESCE(learned_at,CURRENT_TIMESTAMP),revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, a.ErrorMessage, a.ChunkCount, a.ID)
}
