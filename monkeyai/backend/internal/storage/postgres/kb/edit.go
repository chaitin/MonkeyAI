package kb

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/audit"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/kb/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb/query"
	"github.com/jackc/pgx/v5"
)

type editTx struct {
	access
	tx                 pgx.Tx
	actor, kbID, docID string
}

func (s *Store) WithinEdit(ctx context.Context, fn func(kbstore.EditTx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(&editTx{access: access{tx}, tx: tx})
	})
}

func (e *editTx) LockTarget(ctx context.Context, id, actor string) (kbstore.KnowledgeBase, string, error) {
	// 只按真实归属锁库，授权后才取正文。锁文档时再次限定父库。
	var k kbstore.KnowledgeBase
	err := e.tx.QueryRow(ctx, `SELECT k.id,k.ownership_type,k.owner_user_id,k.enabled
        FROM knowledge_bases k JOIN knowledge_base_documents d ON d.kb_id=k.id
        WHERE d.id=$1 FOR UPDATE OF k`, id).Scan(&k.ID, &k.OwnershipType, &k.OwnerUserID, &k.Enabled)
	if err != nil {
		return kbstore.KnowledgeBase{}, "", err
	}
	var role string
	if actor != "" {
		err = e.tx.QueryRow(ctx, `SELECT role FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL FOR SHARE`, actor).Scan(&role)
		if err != nil {
			return kbstore.KnowledgeBase{}, "", err
		}
	}
	e.actor, e.kbID, e.docID = actor, k.ID, id
	return k, role, nil
}

// 系统库写入还依赖计费模式及云身份。缺少 billing 行时保护首次插入。
func (e *editTx) CanUseSystem(ctx context.Context, actor string) (bool, error) {
	tag, err := e.tx.Exec(ctx, `SELECT id FROM settings WHERE key='billing' FOR SHARE`)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		if _, err = e.tx.Exec(ctx, `LOCK TABLE settings IN SHARE MODE`); err != nil {
			return false, err
		}
	}
	if _, err = e.tx.Exec(ctx, `SELECT id FROM user_identities WHERE user_id=$1 AND provider='baizhiyun' AND deleted_at IS NULL FOR SHARE`, actor); err != nil {
		return false, err
	}
	return e.access.CanUseSystem(ctx, actor)
}

// 写入不能只看授权快照。PG 在递归分支内锁住实际经过的成员关系、祖先和授权行。
func (e *editTx) ContentAccess(ctx context.Context, actor, kbID string) (int32, error) {
	var level int32
	err := e.tx.QueryRow(ctx, `WITH RECURSIVE membership AS (
        SELECT group_id FROM group_users WHERE user_id=$1 AND removed_at IS NULL ORDER BY group_id FOR SHARE
    ), ancestors(id,parent_id) AS (
        SELECT g.id,g.parent_id FROM membership m JOIN LATERAL (
            SELECT id,parent_id FROM groups WHERE id=m.group_id AND deleted_at IS NULL FOR SHARE
        ) g ON true
        UNION
        SELECT p.id,p.parent_id FROM ancestors a JOIN LATERAL (
            SELECT id,parent_id FROM groups WHERE id=a.parent_id AND deleted_at IS NULL FOR SHARE
        ) p ON true
    ), grants AS (
        SELECT access_level FROM resource_access_grants
        WHERE resource_type='kb' AND resource_id=$2 AND (user_id=$1 OR all_users OR group_id IN (SELECT id FROM ancestors))
        ORDER BY id FOR SHARE
    ) SELECT COALESCE(max(CASE WHEN access_level='read_write' THEN 2 ELSE 1 END),0) FROM grants`, actor, kbID).Scan(&level)
	return level, err
}

func (e *editTx) LockDocument(ctx context.Context) (kbstore.Document, kbstore.Writer, error) {
	q := New(e.tx)
	doc, err := q.LockDocument(ctx, e.kbID, e.docID)
	if err != nil {
		return kbstore.Document{}, nil, err
	}
	e.docID = doc.ID
	w := writer{Writer: q.Writer(doc.KBID, doc.ID, doc.Revision), queries: sqlc.New(e.tx), kbID: doc.KBID, docID: doc.ID, revision: doc.Revision}
	return doc, w, nil
}

func (e *editTx) AuditUpdate(ctx context.Context) (kbstore.Document, error) {
	if err := RecordChange(ctx, e.tx, e.actor, e.kbID, e.docID, "update"); err != nil {
		return kbstore.Document{}, err
	}
	return New(e.tx).Reader(e.kbID, e.docID).Document(ctx)
}

type writer struct {
	query.Writer
	queries     *sqlc.Queries
	kbID, docID string
	revision    int32
}

func (w writer) CancelLearning(ctx context.Context) error {
	return w.queries.CancelKbLearningJobsByDocument(ctx, &w.docID)
}
func (w writer) DeleteChunks(ctx context.Context) error {
	return w.queries.DeleteKbChunksByDocument(ctx, w.docID)
}
func (w writer) EnqueueLearning(ctx context.Context) error {
	binding, err := w.queries.GetKbEmbedding(ctx, w.kbID)
	if err != nil {
		return err
	}
	rev := w.revision + 1
	params := sqlc.CreateKbLearningJobParams{KbID: w.kbID, DocumentID: &w.docID, Operation: "relearn", DocumentRevision: &rev}
	if binding.EmbeddingModelID != nil && binding.EmbeddingDimension != nil && *binding.EmbeddingDimension > 0 {
		params.EmbeddingModelID, params.EmbeddingDimension = binding.EmbeddingModelID, binding.EmbeddingDimension
	}
	return w.queries.CreateKbLearningJob(ctx, params)
}

func RecordChange(ctx context.Context, tx pgx.Tx, actor, kbID, documentID, action string) error {
	if actor == "" {
		return nil
	}
	if action != "delete" {
		if err := sqlc.New(tx).TouchKbDocumentAuthor(ctx, sqlc.TouchKbDocumentAuthorParams{ID: documentID, UpdatedByUserID: &actor}); err != nil {
			return err
		}
	}
	return audit.Write(ctx, tx, audit.Event{ActorID: actor, Category: "resource", Action: action, TargetType: "kb", TargetID: kbID, Params: resource.Object{"document_id": documentID}})
}
