package query

import (
	"context"
	kb "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

func (q *Queries) LockIndexOwner(ctx context.Context, actor string, k kb.KnowledgeBase) error {
	role, err := one[string](q.row(ctx, "SELECT role FROM users WHERE id=$0 AND status='active' AND deleted_at IS NULL FOR SHARE", actor))
	if err != nil {
		return err
	}
	if (k.OwnershipType == "user" && k.OwnerUserID == actor) || (k.OwnershipType == "system" && role == "admin") {
		return nil
	}
	return kb.ErrStale
}
func (q *Queries) ScheduleIndex(ctx context.Context, id, model string, dim *int32) error {
	if !q.external {
		return kb.ErrStale
	}
	if err := q.apply(ctx, "UPDATE knowledge_base_documents SET status=CASE WHEN chunk_count=0 THEN 'pending' WHEN $1='' THEN 'learned' ELSE 'learning' END,revision=revision+1,error_message=NULL,updated_at=CURRENT_TIMESTAMP WHERE kb_id=$0 AND node_type='document'", id, model); err != nil {
		return err
	}
	return q.apply(ctx, "INSERT INTO knowledge_base_learning_jobs(kb_id,document_id,operation,document_revision,embedding_model_id,embedding_dimension) SELECT kb_id,id,CASE WHEN chunk_count>0 THEN 'rebuild_vector' ELSE 'relearn' END,revision,NULLIF($1,''),$2 FROM knowledge_base_documents WHERE kb_id=$0 AND node_type='document' AND (chunk_count=0 OR $1<>'')", id, model, dim)
}
func (q *Queries) AuditIndex(ctx context.Context, actor, id string) error {
	return q.apply(ctx, "INSERT INTO audits(actor_user_id,target_type,target_id,action) VALUES($0,'kb',$1,'rebuild_vector')", actor, id)
}
