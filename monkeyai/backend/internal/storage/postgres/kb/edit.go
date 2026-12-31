package kb

import (
	"context"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

type Edit struct {
	tx                 pgx.Tx
	actor, kbID, docID string
}

func BindEdit(tx pgx.Tx) *Edit                    { return &Edit{tx: tx} }
func (e *Edit) Target() (actor, book, doc string) { return e.actor, e.kbID, e.docID }

func (e *Edit) ActorActive(ctx context.Context, actor string) (bool, error) {
	return New(e.tx).ActorActive(ctx, actor)
}

func (e *Edit) LockTarget(ctx context.Context, id, actor string) (kbstore.KnowledgeBase, string, error) {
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
		role, err = lockActorRole(ctx, e.tx, actor)
		if err != nil {
			return kbstore.KnowledgeBase{}, "", err
		}
	}
	e.actor, e.kbID, e.docID = actor, k.ID, id
	return k, role, nil
}

// 系统库写入还依赖计费模式及云身份。缺少 billing 行时保护首次插入。
func (e *Edit) LockSystemAccess(ctx context.Context, actor string) error {
	tag, err := e.tx.Exec(ctx, `SELECT id FROM settings WHERE key='billing' FOR SHARE`)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err = e.tx.Exec(ctx, `LOCK TABLE settings IN SHARE MODE`); err != nil {
			return err
		}
	}
	if _, err = e.tx.Exec(ctx, `SELECT id FROM user_identities WHERE user_id=$1 AND provider='baizhiyun' AND deleted_at IS NULL FOR SHARE`, actor); err != nil {
		return err
	}
	return nil
}

// 写入不能只看授权快照。PG 在递归分支内锁住实际经过的成员关系、祖先和授权行。
func (e *Edit) ContentAccess(ctx context.Context, actor, kbID string) (int32, error) {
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

func (e *Edit) LockDocument(ctx context.Context) (kbstore.Document, kbstore.Writer, error) {
	q := New(e.tx)
	doc, err := q.LockDocument(ctx, e.kbID, e.docID)
	if err != nil {
		return kbstore.Document{}, nil, err
	}
	e.docID = doc.ID
	w := q.Writer(doc.KBID, doc.ID, doc.Revision)
	return doc, w, nil
}
