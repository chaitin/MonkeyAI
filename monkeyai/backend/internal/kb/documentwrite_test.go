package kb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDocumentWriteScope(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	book, id, other := resource.ID(), resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id) VALUES($1,'测试','system',$2,$2)`, book, owner)
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_base_documents(id,kb_id,title,content,file_type,created_by_user_id) VALUES($1,$2,'标题','旧正文','md',$3)`, id, book, owner)
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'其他用户','other@example.test')`, other)
	in := DocumentInput{KbID: book, Content: "新正文", ExpectedRevision: 1}
	if out, err := s.UpdateUserDocument(ctx, "", id, in); out != nil || !errors.Is(err, resource.NotFound) {
		t.Fatal("空成员不能成为管理操作")
	}
	admin := chi.NewRouter()
	s.RegisterAdmin(admin)
	w := httptest.NewRecorder()
	admin.ServeHTTP(w, httptest.NewRequest("PUT", "/kb/"+book+"/documents/"+id, strings.NewReader(`{"content":"新正文"}`)))
	var response struct{ Error struct{ Code string } }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != 404 || response.Error.Code != "not_found" {
		t.Fatalf("未登录管理入口：%d %s", w.Code, response.Error.Code)
	}
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='user' WHERE id=$1`, book)
	reviewExec(t, pool, ctx, `CREATE FUNCTION skip_edit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$`)
	reviewExec(t, pool, ctx, `CREATE TRIGGER skip_edit BEFORE UPDATE ON knowledge_base_documents FOR EACH ROW EXECUTE FUNCTION skip_edit()`)
	if out, err := s.UpdateUserDocument(ctx, owner, id, in); out != nil || err == nil || resource.AsError(err).Status != 412 {
		t.Fatalf("零行更新必须拒绝：%v", err)
	}
	// 授权前只能读取归属，不能先查出正文再拒绝。
	reviewExec(t, pool, ctx, `ALTER TABLE knowledge_base_documents RENAME COLUMN content TO hidden_content`)
	if out, err := s.UpdateUserDocument(ctx, other, id, in); out != nil || !errors.Is(err, resource.NotFound) {
		t.Fatalf("无权限不得读取正文：%v", err)
	}
	in.KbID = resource.ID()
	if out, err := s.UpdateUserDocument(ctx, owner, id, in); out != nil || !errors.Is(err, resource.NotFound) {
		t.Fatalf("错误父库不得读取正文：%v", err)
	}
}

func TestDocumentWriteRoutes(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s, book, id := seedLearningKB(t, pool, admin, OperationLearn, "pending")
	hash := sha256.Sum256([]byte(admin))
	reviewExec(t, pool, ctx, `INSERT INTO browser_sessions(token_hash,user_id,authentication_method,expires_at) VALUES($1,$2,'password',now()+interval '1 hour')`, hex.EncodeToString(hash[:]), admin)
	ids := identity.NewService(pool, nil, "")
	router := chi.NewRouter()
	router.Use(ids.RequireAdmin)
	s.RegisterAdmin(router)
	call := func(path string, want int) {
		t.Helper()
		req := httptest.NewRequest("PUT", "/kb/"+path+"/documents/"+id, strings.NewReader(`{"content":"更新正文","expected_revision":1}`))
		req.AddCookie(&http.Cookie{Name: "monkeyai_session", Value: admin})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("管理端更新响应 %d，预期 %d", w.Code, want)
		}
		if want == 202 {
			var doc resource.Object
			if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil || doc.String("updated_by_user_id") != admin || doc.String("content") != "更新正文" || objectInt64(doc["revision"]) != 2 || doc.String("kb_id") != book {
				t.Fatal("写后回读未包含正确的作者、正文和版本")
			}
			if _, ok := doc["storage_key"]; ok {
				t.Fatal("更新响应暴露存储键")
			}
		}
	}
	call(resource.ID(), 404)
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='user' WHERE id=$1`, book)
	call(book, 400)
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='system' WHERE id=$1`, book)
	call(book, 202)
	call(book, 412)
	router = chi.NewRouter()
	router.Use(ids.RequireAdmin, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reviewExec(t, pool, ctx, `UPDATE users SET role='user' WHERE id=$1`, admin)
			next.ServeHTTP(w, r)
		})
	})
	s.RegisterAdmin(router)
	call(book, 404)
	var count int
	reviewQuery(t, pool, ctx, `SELECT count(*) FROM audits WHERE target_id=$1 AND actor_user_id=$2 AND action='update'`, book, admin).Scan(&count)
	if count != 1 {
		t.Fatalf("管理端更新审计数 %d", count)
	}
}

func TestDocumentWriteRevocation(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s, book, id := seedLearningKB(t, pool, owner, OperationLearn, "learned")
	editor, parent, child := resource.ID(), resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'编辑','editor@example.test')`, editor)
	reviewExec(t, pool, ctx, `INSERT INTO groups(id,name,parent_id) VALUES($1,'父组',NULL),($2,'子组',$1)`, parent, child)
	reviewExec(t, pool, ctx, `INSERT INTO group_users(group_id,user_id,assigned_by_user_id) VALUES($1,$2,$3)`, child, editor, owner)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,group_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_write',$3)`, book, parent, owner)
	in := updateInput{actor: editor, id: id, changes: DocumentInput{KbID: book, ExpectedRevision: 1, Content: "已写入"}}
	var expired kbstore.Writer
	// 在锁定目标与提交之间，用第二个连接 NOWAIT 探测可能撤销本次授权的行。
	store := pgkb.NewStore(pool)
	cmd := policy{store: store}.updateCommand(func(ctx context.Context, tx kbstore.EditTx, input updateInput) (documentWrite, error) {
		w, err := authorizeMemberUpdate(ctx, tx, input)
		if err != nil {
			return documentWrite{}, err
		}
		expired = w.writer
		for _, probe := range []struct{ query, arg string }{
			{"SELECT id FROM users WHERE id=$1 FOR UPDATE NOWAIT", editor},
			{"SELECT id FROM group_users WHERE user_id=$1 FOR UPDATE NOWAIT", editor},
			{"SELECT id FROM groups WHERE id=$1 FOR UPDATE NOWAIT", child},
			{"SELECT id FROM groups WHERE id=$1 FOR UPDATE NOWAIT", parent},
			{"SELECT id FROM resource_access_grants WHERE resource_id=$1 FOR UPDATE NOWAIT", book},
		} {
			_, err := pool.Exec(ctx, probe.query, probe.arg)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
				t.Fatalf("授权事实未被锁定：%s %v", probe.query, err)
			}
		}
		return w, nil
	})
	got, err := cmd(ctx, in)
	if err != nil || objectInt64(got["revision"]) != 2 || got.String("updated_by_user_id") != editor {
		t.Fatalf("组授权写入失败：%v", err)
	}
	if _, err := expired.UpdateBody(ctx, kbstore.Metadata{}, "越界"); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatalf("事务外 Writer 未失效：%v", err)
	}
	reviewExec(t, pool, ctx, `UPDATE group_users SET removed_at=now() WHERE user_id=$1`, editor)
	in.changes.ExpectedRevision = 2
	in.changes.Content = "已撤权"
	if out, err := s.cases.UpdateDocument(ctx, in); out != nil || !errors.Is(err, resource.NotFound) {
		t.Fatalf("撤权后不应再写入：%v", err)
	}
	var n int
	reviewQuery(t, pool, ctx, `SELECT count(*) FROM knowledge_base_documents d JOIN knowledge_base_learning_jobs j ON j.document_id=d.id AND j.document_revision=d.revision
        JOIN knowledge_bases k ON k.id=d.kb_id WHERE d.id=$1 AND d.revision=2 AND j.operation='relearn' AND j.status='pending' AND j.embedding_model_id=k.embedding_model_id AND j.embedding_dimension=3`, id).Scan(&n)
	if n != 1 {
		t.Fatal("未按新版本和当前模型登记唯一学习任务")
	}
}

func TestDocumentWriteCommitAndReplay(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s, kbID, id := seedLearningKB(t, pool, actor, OperationLearn, "pending")
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='user' WHERE id=$1`, kbID)
	reviewExec(t, pool, ctx, `CREATE FUNCTION reject_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'commit rejected'; END $$`)
	reviewExec(t, pool, ctx, `CREATE CONSTRAINT TRIGGER reject_commit AFTER INSERT ON audits DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_commit()`)
	in := DocumentInput{KbID: kbID, ExpectedRevision: 1, Content: "本次更新"}
	out, err := s.UpdateUserDocument(ctx, actor, id, in)
	var pgErr *pgconn.PgError
	if out != nil || !errors.As(err, &pgErr) || pgErr.Message != "commit rejected" || web.Cause(err) != pgErr {
		t.Fatalf("提交失败不得发布结果或丢失原因：%v", err)
	}
	reviewExec(t, pool, ctx, `DROP TRIGGER reject_commit ON audits`)
	type result struct {
		doc resource.Object
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for range 2 {
		go func() {
			<-start
			doc, err := s.UpdateUserDocument(ctx, actor, id, in)
			results <- result{doc, err}
		}()
	}
	close(start)
	success, conflict := 0, 0
	for range 2 {
		r := <-results
		switch {
		case r.err == nil && objectInt64(r.doc["revision"]) == 2:
			success++
		case r.err != nil && r.doc == nil && resource.AsError(r.err).Status == 412:
			conflict++
		default:
			t.Errorf("并发更新返回异常：%v", r.err)
		}
	}
	var audits, jobs int
	reviewQuery(t, pool, ctx, `SELECT (SELECT count(*) FROM audits WHERE target_id=$1 AND action='update'),
        (SELECT count(*) FROM knowledge_base_learning_jobs WHERE document_id=$2 AND status='pending' AND document_revision=2)`, kbID, id).Scan(&audits, &jobs)
	if success != 1 || conflict != 1 || audits != 1 || jobs != 1 {
		t.Fatalf("成功=%d 冲突=%d 审计=%d 新任务=%d", success, conflict, audits, jobs)
	}
}

func TestDocumentWritePreservesIndexAndJob(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s, book, id := seedLearningKB(t, pool, owner, OperationLearn, "learning")
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='user' WHERE id=$1`, book)
	reviewExec(t, pool, ctx, `UPDATE knowledge_base_learning_jobs SET document_id=$1 WHERE kb_id=$2`, id, book)
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_base_chunks(kb_id,document_id,chunk_index,content,search_tokens,search_tsv) VALUES($1,$2,0,'索引','索引',to_tsvector('simple','索引'))`, book, id)
	got, err := s.UpdateUserDocument(ctx, owner, id, DocumentInput{Title: "新标题"})
	if err != nil || got.String("content") != "old content" || objectInt64(got["revision"]) != 2 {
		t.Fatalf("元数据更新错误：%v", err)
	}
	var chunks, canceled, pending int
	reviewQuery(t, pool, ctx, `SELECT (SELECT count(*) FROM knowledge_base_chunks WHERE document_id=$1),
        count(*) FILTER(WHERE status='canceled' AND document_revision=1),
        count(*) FILTER(WHERE status='pending' AND document_revision=2 AND operation='relearn')
        FROM knowledge_base_learning_jobs WHERE document_id=$1`, id).Scan(&chunks, &canceled, &pending)
	if chunks != 1 || canceled != 1 || pending != 1 {
		t.Fatalf("元数据变更后分片=%d 取消=%d 重排=%d", chunks, canceled, pending)
	}
}
