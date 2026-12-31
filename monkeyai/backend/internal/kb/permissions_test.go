package kb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/rootgroup"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestKnowledgeBaseContentPermissions(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	service := NewService(resource.NewStore(pool), nil)
	user, other := resource.ID(), resource.ID()
	for _, id := range []string{user, other} {
		if _, err := pool.Exec(ctx, `INSERT INTO users(id,name,email) VALUES($1,'member',$2)`, id, id+"@example.com"); err != nil {
			t.Fatal(err)
		}
	}
	kb, err := service.saveWithAvatar(ctx, admin, "", "", resource.Object{"name": "shared system"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	kbID := kb.String("id")
	grant := func(level string) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err = pgkb.New(tx).LockResource(ctx, kbID); err != nil {
			t.Fatal(err)
		}
		if err = resource.SaveKbGrants(ctx, tx, kbID, admin, []resource.Object{{"user_id": user, "access_level": level}}, false); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	grant("read_only")
	if _, err := service.CreateUserDocument(ctx, user, DocumentInput{KbID: kbID, Title: "denied", Content: "body"}); resource.AsError(err).Status != http.StatusForbidden {
		t.Fatalf("read-only write: %v", err)
	}
	grant("read_write")
	accessible, err := service.GetAccessible(ctx, kbID, user)
	if err != nil {
		t.Fatal(err)
	}
	permissions := accessible["permissions"].(Permissions)
	if !permissions.CanWriteContent || permissions.CanManagePermissions || permissions.CanDeleteKnowledgeBase {
		t.Fatalf("permissions: %+v", permissions)
	}
	doc, err := service.CreateUserDocument(ctx, user, DocumentInput{KbID: kbID, Title: "shared", Content: "body"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.String("updated_by_user_id") != user {
		t.Fatalf("missing author: %v", doc)
	}
	if _, err = service.UpdateUserDocument(ctx, user, doc.String("id"), DocumentInput{Content: "missing revision"}); resource.AsError(err).Status != 428 {
		t.Fatalf("missing version: %v", err)
	}
	updated, err := service.UpdateUserDocument(ctx, user, doc.String("id"), DocumentInput{Content: "new", ExpectedRevision: objectInt64(doc["revision"])})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.UpdateUserDocument(ctx, user, doc.String("id"), DocumentInput{Content: "lost update", ExpectedRevision: objectInt64(doc["revision"])}); resource.AsError(err).Status != 412 {
		t.Fatalf("stale version: %v", err)
	}
	if _, err = service.UpdateUserKB(ctx, user, kbID, `"1"`, resource.Object{"name": "take over"}); !errors.Is(err, resource.NotFound) {
		t.Fatalf("editor changed KB: %v", err)
	}
	if err = service.DeleteUserKB(ctx, user, kbID, `"1"`); !errors.Is(err, resource.NotFound) {
		t.Fatalf("editor deleted KB: %v", err)
	}
	if _, err = service.CreateUserDocument(ctx, other, DocumentInput{KbID: kbID, Title: "unshared", Content: "body"}); !errors.Is(err, resource.NotFound) {
		t.Fatalf("outsider: %v", err)
	}
	// Existing MCP tools use the same per-user write permission and version checks.
	params, _ := json.Marshal(map[string]any{"name": "kb_update_document", "arguments": map[string]any{"kb_id": kbID, "document_id": doc.String("id"), "content": "MCP edit", "expected_revision": updated["revision"]}})
	if _, err = service.callMCPTool(ctx, user, params); err != nil {
		t.Fatal(err)
	}
	// Revocation wins the KB lock before a blocked mutation rechecks permission.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pgkb.New(tx).LockResource(ctx, kbID); err != nil {
		t.Fatal(err)
	}
	if err = resource.SaveKbGrants(ctx, tx, kbID, admin, []resource.Object{{"user_id": user, "access_level": "read_only"}}, false); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, e := service.CreateUserDocument(ctx, user, DocumentInput{KbID: kbID, Title: "revoked", Content: "body"})
		result <- e
	}()
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-result:
		if resource.AsError(err).Status != 403 {
			t.Fatalf("revoked write: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("write blocked after revoke")
	}
	grant("read_write")
	current, err := service.GetDocument(ctx, doc.String("id"))
	if err != nil {
		t.Fatal(err)
	}
	if err = service.deleteDocument(ctx, nil, doc.String("id"), user, objectInt64(current["revision"])); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE knowledge_bases SET enabled=false WHERE id=$1`, kbID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.CreateUserDocument(ctx, user, DocumentInput{KbID: kbID, Title: "disabled", Content: "body"}); !errors.Is(err, resource.NotFound) {
		t.Fatalf("disabled write: %v", err)
	}
}

func TestDocumentUpdateAuthorizationAndRollback(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	book, err := s.CreateUserKB(ctx, owner, resource.Object{"name": "事务验证"})
	if err != nil {
		t.Fatal(err)
	}
	kbID := book.String("id")
	doc, err := s.CreateUserDocument(ctx, owner, DocumentInput{KbID: kbID, Title: "文档", Content: "原文"})
	if err != nil {
		t.Fatal(err)
	}
	docID, reader := doc.String("id"), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'读者','reader@example.com')`, reader)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id)
		VALUES('kb',$1,$2,'read_only',$3)`, kbID, reader, owner)
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_base_chunks(kb_id,document_id,chunk_index,content,search_tokens,search_tsv)
		VALUES($1,$2,0,'原文','原文',to_tsvector('simple','原文'))`, kbID, docID)
	snapshot := func() string {
		t.Helper()
		var state string
		reviewQuery(t, pool, ctx, `SELECT jsonb_build_array(to_jsonb(d),
			(SELECT jsonb_agg(c ORDER BY c.id) FROM knowledge_base_chunks c WHERE c.document_id=d.id),
			(SELECT jsonb_agg(j ORDER BY j.id) FROM knowledge_base_learning_jobs j WHERE j.document_id=d.id),
			(SELECT count(*) FROM audits WHERE target_id=d.kb_id AND action='update'))::text
			FROM knowledge_base_documents d WHERE d.id=$1`, docID).Scan(&state)
		return state
	}
	before := snapshot()
	in := DocumentInput{KbID: kbID, Content: "新正文", ExpectedRevision: objectInt64(doc["revision"])}
	if _, err := s.GetAccessibleDocumentInKB(ctx, reader, kbID, docID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateUserDocument(ctx, reader, docID, in); err == nil || resource.AsError(err).Status != http.StatusForbidden {
		t.Fatalf("只读成员应被拒绝: %v", err)
	}
	wrong := in
	wrong.KbID = resource.ID()
	if _, err := s.GetAccessibleDocumentInKB(ctx, owner, wrong.KbID, docID); !errors.Is(err, resource.NotFound) {
		t.Fatalf("详情未校验父库: %v", err)
	}
	if _, err := s.UpdateUserDocument(ctx, owner, docID, wrong); !errors.Is(err, resource.NotFound) {
		t.Fatalf("更新未校验父库: %v", err)
	}
	if snapshot() != before {
		t.Fatal("被拒绝的操作改变了文档、索引、任务或审计")
	}

	// 让事务最后的审计写入失败，验证前面的正文、分片和任务变更一并撤销。
	reviewExec(t, pool, ctx, `ALTER TABLE audits ADD CONSTRAINT reject_kb_update CHECK (target_type <> 'kb' OR action <> 'update') NOT VALID`)
	result, err := s.UpdateUserDocument(ctx, owner, docID, in)
	var pgErr *pgconn.PgError
	if result != nil || !errors.As(err, &pgErr) || pgErr.ConstraintName != "reject_kb_update" {
		t.Fatalf("应在审计阶段失败且不返回文档: %v", err)
	}
	if snapshot() != before {
		t.Fatal("审计失败未完整回滚")
	}
	reviewExec(t, pool, ctx, `ALTER TABLE audits DROP CONSTRAINT reject_kb_update`)
	updated, err := s.UpdateUserDocument(ctx, owner, docID, in)
	if err != nil || updated.String("content") != in.Content || objectInt64(updated["revision"]) != in.ExpectedRevision+1 {
		t.Fatalf("回滚后原版本应可重试一次: %v", err)
	}
	var chunks, pending, audits int
	reviewQuery(t, pool, ctx, `SELECT
		(SELECT count(*) FROM knowledge_base_chunks WHERE document_id=$1),
		(SELECT count(*) FROM knowledge_base_learning_jobs WHERE document_id=$1 AND status='pending' AND operation='relearn'),
		(SELECT count(*) FROM audits WHERE target_type='kb' AND target_id=$2 AND actor_user_id=$3 AND action='update')`,
		docID, kbID, owner).Scan(&chunks, &pending, &audits)
	if chunks != 0 || pending != 1 || audits != 1 {
		t.Fatalf("重试结果异常: 旧分片=%d 待学习=%d 更新审计=%d", chunks, pending, audits)
	}
}

func TestKnowledgeBaseGrantIdentityAndInheritance(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	service := NewService(resource.NewStore(pool), nil)
	kb, err := service.saveWithAvatar(ctx, admin, "", "", resource.Object{"name": "grant inheritance"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, user, parent, child := kb.String("id"), resource.ID(), resource.ID(), resource.ID()
	if _, err = pool.Exec(ctx, `INSERT INTO users(id,name,email) VALUES($1,'member',$2)`, user, user+"@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO groups(id,name) VALUES($1,'parent')`, parent); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO groups(id,name,parent_id) VALUES($1,'child',$2)`, child, parent); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO group_users(group_id,user_id,assigned_by_user_id) VALUES($1,$2,$3)`, child, user, admin); err != nil {
		t.Fatal(err)
	}
	save := func(entries []resource.Object) error {
		tx, e := pool.Begin(ctx)
		if e != nil {
			return e
		}
		defer tx.Rollback(context.Background())
		if _, e = pgkb.New(tx).LockResource(ctx, id); e != nil {
			return e
		}
		if e = resource.SaveKbGrants(ctx, tx, id, admin, entries, false); e != nil {
			return e
		}
		return tx.Commit(ctx)
	}
	if err = save([]resource.Object{{"group_id": parent, "access_level": "read_write"}, {"user_id": user, "access_level": "read_only"}}); err != nil {
		t.Fatal(err)
	}
	before, err := resource.Grants(ctx, pool, "kb", id)
	if err != nil {
		t.Fatal(err)
	}
	current, err := service.GetAccessible(ctx, id, user)
	if err != nil {
		t.Fatal(err)
	}
	if !current["permissions"].(Permissions).CanWriteContent {
		t.Fatal("parent group write was overridden by user read")
	}
	// Old clients omit access_level: preserve permissions and grant IDs.
	if err = save([]resource.Object{{"group_id": parent}, {"user_id": user}}); err != nil {
		t.Fatal(err)
	}
	after, err := resource.Grants(ctx, pool, "kb", id)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatalf("legacy save rewrote grants: %v -> %v", before, after)
	}
	if err = save([]resource.Object{{"user_id": user}, {"user_id": user}}); err == nil {
		t.Fatal("duplicate subject accepted")
	}
	if err = save([]resource.Object{{"user_id": user, "access_level": "manage"}}); err == nil {
		t.Fatal("third permission accepted")
	}
	if err = save([]resource.Object{{"user_id": user, "access_level": "read_only"}}); err != nil {
		t.Fatal(err)
	}
	current, err = service.GetAccessible(ctx, id, user)
	if err != nil {
		t.Fatal(err)
	}
	if current["permissions"].(Permissions).CanWriteContent {
		t.Fatal("removed group grant still writable")
	}
}

func TestPersonalKnowledgeBaseRootGroupGrants(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	store := resource.NewStore(pool)
	service := NewService(store, nil)
	member := resource.ID()
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,name,email) VALUES($1,'member',$2)`, member, member+"@example.com"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"share", "save"} {
		t.Run(mode, func(t *testing.T) {
			kb, err := service.CreateUserKB(ctx, owner, resource.Object{"name": "root grant " + mode})
			if err != nil {
				t.Fatal(err)
			}
			id := kb.String("id")
			kinds := map[string]resource.Shareable{"kb": service}
			input := resource.ShareInput{Resources: []resource.ShareResource{{Type: "kb", ID: id}}, GroupIDs: []string{rootgroup.ID}}
			if err = store.Share(ctx, member, input, false, kinds); err == nil {
				t.Fatal("non-owner granted access")
			}
			for _, level := range []string{"read_only", "read_write"} {
				if mode == "share" {
					input.AccessLevel = level
					err = store.Share(ctx, owner, input, false, kinds)
				} else {
					tx, beginErr := pool.Begin(ctx)
					if beginErr != nil {
						t.Fatal(beginErr)
					}
					defer tx.Rollback(ctx)
					if _, err = pgkb.New(tx).LockResource(ctx, id); err != nil {
						t.Fatal(err)
					}
					err = resource.SaveKbGrants(ctx, tx, id, owner, []resource.Object{{"group_id": rootgroup.ID, "access_level": level}}, true)
					if err == nil {
						err = tx.Commit(ctx)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				accessible, err := service.GetAccessible(ctx, id, member)
				if err != nil {
					t.Fatal(err)
				}
				permissions := accessible["permissions"].(Permissions)
				if permissions.CanWriteContent != (level == "read_write") || permissions.CanManagePermissions {
					t.Fatalf("unexpected root grant permissions: %+v", permissions)
				}
				grants, err := resource.Grants(ctx, pool, "kb", id)
				if err != nil {
					t.Fatal(err)
				}
				if len(grants) != 1 || grants[0].String("group_id") != rootgroup.ID {
					t.Fatalf("unexpected grants: %v", grants)
				}
			}
			if err = store.Share(ctx, owner, input, true, kinds); err != nil {
				t.Fatal(err)
			}
			if _, err = service.GetAccessible(ctx, id, member); !errors.Is(err, resource.NotFound) {
				t.Fatalf("revoked access: %v", err)
			}
		})
	}
}
