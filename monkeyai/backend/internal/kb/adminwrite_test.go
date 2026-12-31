package kb

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func adminMutation(t *testing.T, router http.Handler, cookie *http.Cookie, id, body, match string, status int, code string) *httptest.ResponseRecorder {
	t.Helper()
	method, path := http.MethodDelete, "/kb/"+id
	if body != "" {
		method, path = http.MethodPatch, path+"/enabled"
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-None-Match", "*")
	if match != "" {
		req.Header.Set("If-Match", match)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("%s 状态 %d，期望 %d", method, w.Code, status)
	}
	if status >= 400 {
		var out struct {
			Error resource.Object `json:"error"`
		}
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Error["code"] != code || w.Header().Get("ETag") != "" {
			t.Fatalf("%s 错误协议不符，期望 %s", method, code)
		}
		if refs, ok := out.Error["references"]; !ok || refs != nil {
			t.Fatal("错误缺少空引用字段")
		}
	}
	if status == 204 && (w.Body.Len() != 0 || w.Header().Get("ETag") != "") {
		t.Fatal("删除成功不应返回正文或版本头")
	}
	return w
}

func TestAdminLockedTarget(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s, id, _ := seedLearningKB(t, pool, admin, OperationLearn, "pending")
	other := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'普通成员','manage@example.test')`, other)
	for _, actor := range []string{"", other} {
		in := adminChange{actor: actor, id: id, match: `"1"`}
		if got, err := s.cases.SetEnabled(ctx, in); got != "" || !errors.Is(err, resource.NotFound) {
			t.Fatal("非管理员不能启停系统库")
		}
		if got, err := s.cases.Delete(ctx, in); got != "" || !errors.Is(err, resource.NotFound) {
			t.Fatal("非管理员不能删除系统库")
		}
	}
	in := adminChange{actor: admin, id: id, match: `"1"`}
	if got, err := s.cases.SetEnabled(ctx, in); err != nil || got != id {
		t.Fatalf("独立启停失败：%v", err)
	}
	if got, err := s.cases.Delete(ctx, in); got != "" || !errors.Is(err, resource.Conflict) {
		t.Fatal("过期删除应拒绝")
	}
	if got, err := s.Get(ctx, id); err != nil || got.Bool("enabled") || got.Int("revision") != 2 {
		t.Fatal("启停或删除版本不符")
	}
	in.match = `"2"`
	if got, err := s.cases.Delete(ctx, in); err != nil || got != id {
		t.Fatalf("独立删除失败：%v", err)
	}
}

func TestAdminWriteLocks(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	_, id, _ := seedLearningKB(t, pool, actor, OperationLearn, "pending")
	in := adminChange{actor: actor, id: id, match: `"1"`}
	var saved adminTx
	err := catalogStore{pool}.WithinAdmin(ctx, func(tx adminTx) error {
		if err := lockAdminChange(ctx, tx, in, "enabled"); err != nil {
			return err
		}
		saved = tx
		for _, probe := range []struct{ query, arg string }{
			{`SELECT id FROM knowledge_bases WHERE id=$1 FOR UPDATE NOWAIT`, id},
			{`SELECT id FROM users WHERE id=$1 FOR UPDATE NOWAIT`, actor},
		} {
			_, err := pool.Exec(ctx, probe.query, probe.arg)
			var dbErr *pgconn.PgError
			if !errors.As(err, &dbErr) || dbErr.Code != "55P03" {
				t.Fatalf("写入期间目标或角色锁未生效：%v", err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := saved.SetEnabled(ctx, false); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatal("提交后仍能使用写入目标")
	}
}

func TestAdminWriteCommit(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s, id, _ := seedLearningKB(t, pool, actor, OperationLearn, "pending")
	s.WithStorage(adminCleanup{cleanup: func(context.Context, string) error { t.Fatal("提交失败后不能清理图片"); return nil }})
	reviewExec(t, pool, ctx, `CREATE FUNCTION reject_admin_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'commit rejected'; END $$`)
	reviewExec(t, pool, ctx, `CREATE CONSTRAINT TRIGGER reject_admin_commit AFTER INSERT ON audits DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_admin_commit()`)
	var dbErr *pgconn.PgError
	if out, err := s.SetEnabled(ctx, actor, id, `"1"`, false); out != nil || !errors.As(err, &dbErr) || dbErr.Message != "commit rejected" {
		t.Fatal("启停提交失败应保留原因且不返回成功结果")
	}
	if err := s.Delete(ctx, actor, id, `"1"`); !errors.As(err, &dbErr) || dbErr.Message != "commit rejected" {
		t.Fatal("删除提交失败未返回原始原因")
	}
	if item, err := s.Get(ctx, id); err != nil || !item.Bool("enabled") || item.Int("revision") != 1 {
		t.Fatal("提交失败却改变了知识库")
	}
	reviewExec(t, pool, ctx, `DROP TRIGGER reject_admin_commit ON audits`)
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() { <-start; _, err := s.SetEnabled(ctx, actor, id, `"1"`, false); results <- err }()
	}
	close(start)
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, resource.Conflict) {
		t.Fatal("并发使用同一修订号只能成功一次")
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audits WHERE target_type='kb' AND target_id=$1`, id).Scan(&n); err != nil || n != 1 {
		t.Fatal("失败或重放产生了额外审计")
	}
}

func TestAdminWriteWithoutCRUD(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s, id, _ := seedLearningKB(t, pool, admin, OperationLearn, "pending")
	assertNoCRUD(t)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	cookie := detailSession(t, pool, admin)
	adminMutation(t, router, cookie, id, `{"enabled":false}`, `"1"`, 200, "")
	adminMutation(t, router, cookie, id, "", `"2"`, 204, "")
	if _, err := s.Get(ctx, id); err == nil {
		t.Fatal("成功删除后仍有记录")
	}
}

func TestAdminWriteRevocation(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s, id, _ := seedLearningKB(t, pool, admin, OperationLearn, "pending")
	cookie := detailSession(t, pool, admin)
	ids := identity.NewService(pool, nil, "")
	for _, body := range []string{`{"enabled":false}`, ""} {
		for _, change := range []string{"role='user'", "status='disabled'"} {
			router := chi.NewRouter()
			router.Use(ids.RequireAdmin, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					reviewExec(t, pool, ctx, "UPDATE users SET "+change+" WHERE id=$1", admin)
					next.ServeHTTP(w, r)
				})
			})
			s.RegisterAdmin(router)
			adminMutation(t, router, cookie, id, body, `"1"`, 404, "not_found")
			reviewExec(t, pool, ctx, `UPDATE users SET role='admin',status='active' WHERE id=$1`, admin)
		}
		bare := chi.NewRouter()
		s.RegisterAdmin(bare)
		adminMutation(t, bare, cookie, id, body, `"1"`, 404, "not_found")
	}
	if out, err := s.Get(ctx, id); err != nil || !out.Bool("enabled") || out.Int("revision") != 1 {
		t.Fatal("失权后仍修改了系统库")
	}
}

func TestAdminMutationContract(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	cookie := detailSession(t, pool, admin)
	system, personal := resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id,avatar_s3_key) VALUES($1,'系统','system',$3,$3,'internal-avatar'),($2,'个人','user',$3,$3,'')`, system, personal, admin)
	const disable = `{"enabled":false,"name":"忽略"}`
	for _, body := range []string{"", disable} {
		adminMutation(t, router, cookie, personal, body, `"1"`, 400, "invalid_request")
		adminMutation(t, router, cookie, resource.ID(), body, `"1"`, 404, "not_found")
		for _, bad := range []string{"", "1", `W/"1"`, `"2"`, "*"} {
			adminMutation(t, router, cookie, system, body, bad, 412, "revision_conflict")
		}
	}
	for _, bad := range []string{`{}`, `{"enabled":"false"}`, `{"enabled":null}`, `{"enabled":0}`} {
		adminMutation(t, router, cookie, system, bad, `"1"`, 400, "invalid_request")
	}
	for _, bad := range []string{`{`, `[]`, `{} {}`} {
		adminMutation(t, router, cookie, system, bad, `"1"`, 400, "invalid_json")
	}
	for _, tc := range []struct {
		body, match, next string
		enabled           bool
	}{
		{disable, `"1"`, `"2"`, false}, {disable, `"2"`, `"3"`, false}, {`{"enabled":true}`, `"3"`, `"4"`, true},
	} {
		w := adminMutation(t, router, cookie, system, tc.body, tc.match, 200, "")
		var out resource.Object
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out["name"] != "系统" || out["enabled"] != tc.enabled || out["index_job_summary"] == nil || out["avatar_path"] == nil || out["version"] != nil || strings.Contains(w.Body.String(), "internal-avatar") || out["owner_user_id"] != nil {
			t.Fatal("启停响应未保持管理端详情格式")
		}
		if w.Header().Get("ETag") != tc.next || w.Header().Get("Cache-Control") != "private, no-cache" {
			t.Fatal("启停应按已发布修订号回传版本")
		}
	}
	adminMutation(t, router, cookie, system, "", `"4"`, 204, "")
	var enabled, deleted, total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE action='enabled'),count(*) FILTER(WHERE action='delete'),count(*) FROM audits WHERE target_type='kb' AND target_id=$1 AND actor_user_id=$2 AND category='resource'`, system, admin).Scan(&enabled, &deleted, &total); err != nil || enabled != 3 || deleted != 1 || total != 4 {
		t.Fatalf("审计次数或操作人错误：%v", err)
	}
}

type adminCleanup struct {
	resource.Storage
	cleanup func(context.Context, string) error
}

func (a adminCleanup) DeletePrefix(ctx context.Context, prefix string) error {
	return a.cleanup(ctx, prefix)
}

func TestAdminDeleteRollback(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s, id, doc := seedLearningKB(t, pool, admin, OperationLearn, "pending")
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,all_users,access_level,granted_by_user_id) VALUES('kb',$1,true,'read_only',$2)`, id, admin)
	called := 0
	s.WithStorage(adminCleanup{cleanup: func(ctx context.Context, prefix string) error {
		called++
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM knowledge_bases WHERE id=$1)`, id).Scan(&exists); err != nil || exists || prefix != assetPrefix(id) {
			t.Fatal("删除图片目录时提交尚不可见或目录错误")
		}
		return context.DeadlineExceeded
	}})
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	cookie := detailSession(t, pool, admin)
	reviewExec(t, pool, ctx, `CREATE FUNCTION block_delete_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit unavailable'; END $$`)
	reviewExec(t, pool, ctx, `CREATE TRIGGER block_delete BEFORE INSERT ON audits FOR EACH ROW EXECUTE FUNCTION block_delete_audit()`)
	adminMutation(t, router, cookie, id, "", `"1"`, 500, "resource_error")
	var restored bool
	err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM knowledge_bases k JOIN knowledge_base_documents d ON d.kb_id=k.id JOIN knowledge_base_learning_jobs j ON j.kb_id=k.id JOIN resource_access_grants g ON g.resource_id=k.id WHERE k.id=$1 AND k.revision=1 AND d.id=$2)`, id, doc).Scan(&restored)
	if err != nil || !restored || called != 0 {
		t.Fatal("审计失败没有完整回滚，或提前清理了对象")
	}
	reviewExec(t, pool, ctx, `DROP TRIGGER block_delete ON audits`)
	adminMutation(t, router, cookie, id, "", `"1"`, 204, "")
	if called != 1 {
		t.Fatal("提交后应清理一次，清理失败不能反转已提交的删除")
	}
}

func TestAdminImportedReadOnly(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s, id, _ := seedLearningKB(t, pool, admin, OperationLearn, "pending")
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	cookie := detailSession(t, pool, admin)
	// 当前正式绑定约束不含 kb；仅在一次性测试 schema 模拟已有绑定，不修改迁移。
	reviewExec(t, pool, ctx, `ALTER TABLE resource_import_bindings RENAME TO original_bindings`)
	reviewExec(t, pool, ctx, `CREATE TABLE resource_import_bindings (resource_type text,resource_id uuid,retired_at timestamptz)`)
	reviewExec(t, pool, ctx, `INSERT INTO resource_import_bindings(resource_type,resource_id) VALUES('kb',$1)`, id)
	for _, body := range []string{"", `{"enabled":false}`} {
		adminMutation(t, router, cookie, id, body, `"99"`, 409, "package_resource_read_only")
	}
}
