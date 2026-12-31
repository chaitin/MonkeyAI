package query

import (
	"context"
	"errors"
	kb "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

func (q reads) expiry() string {
	if q.flavor == sb.MySQL {
		return "CURRENT_TIMESTAMP(6) - INTERVAL 5 MINUTE"
	}
	return "clock_timestamp() - INTERVAL '5 minutes'"
}
func (q reads) validAttempt() string {
	return "id=$0 AND attempts=$1 AND locked_by=$2 AND status='running' AND locked_at >= " + q.expiry()
}
func (q *Queries) LockKnowledgeLearningAdmission(ctx context.Context) error {
	if q.flavor == sb.PostgreSQL {
		return q.apply(ctx, "SELECT pg_advisory_xact_lock(731246801)")
	}
	_, err := one[string](q.row(ctx, "SELECT name FROM kb_mutex WHERE name='admission' FOR UPDATE"))
	return err
}
func (q reads) CountRunningKnowledgeJobs(ctx context.Context) (int64, error) {
	return one[int64](q.row(ctx, "SELECT COUNT(*) FROM knowledge_base_learning_jobs WHERE status IN ('running','canceled') AND locked_at >= "+q.expiry()))
}
func (q *Queries) ClaimKbLearningJob(ctx context.Context, worker *string) (kb.Job, error) {
	const cols = "id,kb_id,document_id,operation,attempts,max_attempts,document_revision,embedding_model_id,embedding_dimension"
	due := "((status='pending' AND available_at<=CURRENT_TIMESTAMP(6)) OR (status='running' AND locked_at<" + q.expiry() + "))"
	pick := "SELECT id,attempts FROM knowledge_base_learning_jobs WHERE " + due + " ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED"
	set := "status='running', attempts=attempts+1,locked_at=CURRENT_TIMESTAMP(6),locked_by=$0,updated_at=CURRENT_TIMESTAMP(6)"
	var j kb.Job
	args := []any{&j.ID, &j.KbID, &j.DocumentID, &j.Operation, &j.Attempts, &j.MaxAttempts, &j.DocumentRevision, &j.EmbeddingModelID, &j.EmbeddingDimension}
	if q.flavor == sb.PostgreSQL {
		err := q.row(ctx, "UPDATE knowledge_base_learning_jobs SET "+set+" WHERE id=(SELECT id FROM ("+pick+") candidate) RETURNING "+cols, worker).Scan(args...)
		return j, err
	}
	var id string
	var prev int32
	if err := q.row(ctx, pick).Scan(&id, &prev); err != nil {
		return j, err
	}
	n, err := q.change(ctx, "UPDATE knowledge_base_learning_jobs SET "+set+" WHERE id=$1 AND attempts=$2 AND "+due, worker, id, prev)
	if err != nil {
		return j, err
	}
	if n != 1 {
		return j, errors.New("任务已被其他执行者领取")
	}
	err = q.row(ctx, "SELECT "+cols+" FROM knowledge_base_learning_jobs WHERE id=$0 FOR UPDATE", id).Scan(args...)
	return j, err
}
func (q *Queries) GetKbLearningJobStatus(ctx context.Context, a kb.Attempt) (string, error) {
	return one[string](q.row(ctx, "SELECT status FROM knowledge_base_learning_jobs WHERE "+q.validAttempt()+" FOR UPDATE", a.ID, a.Attempts, a.WorkerID))
}
func (q *Queries) RenewKbLearningJob(ctx context.Context, a kb.Attempt) (int64, error) {
	now := "clock_timestamp()"
	if q.flavor == sb.MySQL {
		now = "CURRENT_TIMESTAMP(6)"
	}
	return q.change(ctx, "UPDATE knowledge_base_learning_jobs SET locked_at="+now+",updated_at="+now+" WHERE "+q.validAttempt(), a.ID, a.Attempts, a.WorkerID)
}
func (q *Queries) ReleaseCanceledKnowledgeJob(ctx context.Context, a kb.Attempt) error {
	return q.apply(ctx, "UPDATE knowledge_base_learning_jobs SET locked_at=NULL,locked_by=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$0 AND attempts=$1 AND locked_by=$2 AND status='canceled'", a.ID, a.Attempts, a.WorkerID)
}
func (q *Queries) AdvanceKbLearningJobRevision(ctx context.Context, a kb.Attempt) error {
	return q.apply(ctx, `UPDATE knowledge_base_learning_jobs SET document_revision=(SELECT d.revision FROM knowledge_base_documents d WHERE d.id=knowledge_base_learning_jobs.document_id),updated_at=CURRENT_TIMESTAMP WHERE document_revision IS NOT NULL AND `+q.validAttempt(), a.ID, a.Attempts, a.WorkerID)
}
func (q *Queries) FinishKbLearningJob(ctx context.Context, a kb.Attempt) error {
	return q.apply(ctx, `UPDATE knowledge_base_learning_jobs SET status='succeeded',error_message=NULL,locked_at=NULL,locked_by=NULL,finished_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE `+q.validAttempt(), a.ID, a.Attempts, a.WorkerID)
}
func (q *Queries) FailKbLearningJob(ctx context.Context, a kb.Failure) error {
	retry := "CURRENT_TIMESTAMP + INTERVAL '15 seconds'"
	if q.flavor == sb.MySQL {
		retry = "CURRENT_TIMESTAMP + INTERVAL 15 SECOND"
	}
	return q.apply(ctx, `UPDATE knowledge_base_learning_jobs SET status=CASE WHEN attempts>=max_attempts THEN 'failed' ELSE 'pending' END,
 available_at=CASE WHEN attempts>=max_attempts THEN available_at ELSE `+retry+` END,error_message=$3,locked_at=NULL,locked_by=NULL,
 finished_at=CASE WHEN attempts>=max_attempts THEN CURRENT_TIMESTAMP ELSE NULL END,updated_at=CURRENT_TIMESTAMP WHERE `+q.validAttempt(), a.ID, a.Attempts, a.WorkerID, a.ErrorMessage)
}
func (q *Queries) CreateKbLearningJob(ctx context.Context, a kb.Enqueue) error {
	if q.flavor == sb.MySQL && !q.external {
		if a.Operation == "rebuild_model" || a.Operation == "rebuild_vector" {
			return errors.New("仅全文模式不能创建向量任务")
		}
		a.EmbeddingModelID = nil
		a.EmbeddingDimension = nil
	}
	return q.apply(ctx, `INSERT INTO knowledge_base_learning_jobs(kb_id,document_id,operation,document_revision,embedding_model_id,embedding_dimension) VALUES($0,$1,$2,$3,$4,$5)`, a.KbID, a.DocumentID, a.Operation, a.DocumentRevision, a.EmbeddingModelID, a.EmbeddingDimension)
}

const cancelJobs = "UPDATE knowledge_base_learning_jobs SET status='canceled',updated_at=CURRENT_TIMESTAMP,finished_at=CURRENT_TIMESTAMP WHERE status IN ('pending','running') AND "

func (q *Queries) CancelKbLearningJobs(ctx context.Context, id string) error {
	return q.apply(ctx, cancelJobs+"kb_id=$0", id)
}
func (q *Queries) CancelKbLearningJobsByDocument(ctx context.Context, id *string) error {
	return q.apply(ctx, cancelJobs+"document_id=$0", id)
}
func (q *Queries) DeleteKbLearningJobsByKb(ctx context.Context, id string) error {
	return q.apply(ctx, "DELETE FROM knowledge_base_learning_jobs WHERE kb_id=$0", id)
}
