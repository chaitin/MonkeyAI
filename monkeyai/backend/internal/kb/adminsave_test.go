package kb

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func adminSaveRequest(t *testing.T, router http.Handler, cookie *http.Cookie, id, match string, in resource.Object, image []byte, status int, code string) resource.Object {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	body, kind := bytes.NewBuffer(raw), "application/json"
	if image != nil {
		body, kind = kbMultipart(t, string(raw), image)
	}
	method, path := http.MethodPost, "/kb"
	if id != "" {
		method, path = http.MethodPut, "/kb/"+id
	}
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Content-Type", kind)
	req.Header.Set("If-None-Match", "*")
	if match != "" {
		req.Header.Set("If-Match", match)
	}
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var out resource.Object
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("%s 保存状态 %d，预期 %d", method, w.Code, status)
	}
	if status != 200 {
		e, _ := out["error"].(map[string]any)
		if ref, ok := e["references"]; !ok || ref != nil || e["code"] != code || w.Header().Get("ETag") != "" {
			t.Fatalf("保存错误协议不符，预期 %s，实际 %v", code, e["code"])
		}
		return nil
	}
	if w.Header().Get("ETag") != fmt.Sprintf(`"%v"`, out["revision"]) || w.Header().Get("Cache-Control") != "private, no-cache" || out["index_job_summary"] == nil {
		t.Fatal("保存必须返回带修订号的管理端详情")
	}
	for _, key := range []string{"version", "avatar_s3_key", "owner_user_id", "actor_id", "_match"} {
		if _, ok := out[key]; ok {
			t.Fatalf("保存返回多余字段 %s", key)
		}
	}
	return out
}

func TestAdminSaveLocks(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	_, id, _ := seedLearningKB(t, pool, admin, OperationLearn, "pending")
	other := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,owner_user_id,created_by_user_id) VALUES($1,'另一库',$2,$2)`, other, admin)
	for _, target := range []string{"", id} {
		var saved pgkb.SaveTarget
		err := catalogStore{pool}.WithinAdmin(ctx, func(tx adminTx) error {
			in := adminSaveInput{actor: admin, id: target, match: `"1"`, fields: resource.Object{"name": "保存目标", "id": other}}
			plan, err := authorizeAdminSave(ctx, tx, in)
			if err != nil {
				return err
			}
			saved = plan.target
			if _, err := tx.LockSave(ctx, admin, other); !errors.Is(err, resource.Conflict) {
				t.Fatal("管理写入不能重新绑定目标")
			}
			probe := func(query, arg string) {
				t.Helper()
				_, err := pool.Exec(ctx, query, arg)
				var dbErr *pgconn.PgError
				if !errors.As(err, &dbErr) || dbErr.Code != "55P03" {
					t.Fatal("授权事实未锁定")
				}
			}
			probe(`SELECT id FROM users WHERE id=$1 FOR UPDATE NOWAIT`, admin)
			if target != "" {
				probe(`SELECT id FROM knowledge_bases WHERE id=$1 FOR UPDATE NOWAIT`, target)
			}
			in.id, plan.target.Current.ID = other, other
			if err := writeAdminSave(ctx, plan, in); err != nil {
				return err
			}
			_, err = finishAdminSave(ctx, tx, plan)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := saved.SetAvatar(ctx, "stale"); !errors.Is(err, pgx.ErrTxClosed) {
			t.Fatal("写入目标在事务外仍有效")
		}
	}
	var untouched bool
	reviewQuery(t, pool, ctx, `SELECT name='另一库' AND revision=1 AND NOT EXISTS(SELECT 1 FROM audits WHERE target_id=$1) FROM knowledge_bases WHERE id=$1`, other).Scan(&untouched)
	if !untouched {
		t.Fatal("授权后切换到了未锁定的目标")
	}
}

func TestAdminSaveCommand(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	other := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'普通成员','other-save@example.test')`, other)
	run := func(actor, id, match string) (string, error) {
		return s.cases.SaveAdmin(ctx, adminSaveInput{actor: actor, id: id, match: match, fields: resource.Object{"name": "  保存  ", "actor_id": other, "id": other, "unused": func() {}}})
	}
	for _, actor := range []string{"", other} {
		if got, err := run(actor, "", ""); got != "" || !errors.Is(err, resource.NotFound) {
			t.Fatal("非管理员创建了系统库")
		}
	}
	id, err := run(admin, "", "")
	if err != nil || id == "" || id == other {
		t.Fatalf("新命令创建失败：%v", err)
	}
	if got, err := run(other, id, `"1"`); got != "" || !errors.Is(err, resource.NotFound) {
		t.Fatal("普通成员修改了系统库")
	}
	if got, err := run(admin, id, `"2"`); got != "" || !errors.Is(err, resource.Conflict) {
		t.Fatal("新命令未拒绝过期更新")
	}
	if got, err := run(admin, id, `"1"`); got != id || err != nil {
		t.Fatalf("新命令未更新锁定的库：%v", err)
	}
	row, err := s.Get(ctx, id)
	if err != nil || row.Int("revision") != 2 || row["name"] != "保存" || row["created_by_user_id"] != admin || !row.Bool("enabled") || row["embedding_model_id"] != nil {
		t.Fatal("创建或更新字段不符合既有契约")
	}
}

func TestAdminSaveRevocation(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s, id, _ := seedLearningKB(t, pool, admin, OperationLearn, "pending")
	storage := &avatarStorage{files: map[string][]byte{}}
	s.WithStorage(storage)
	cookie := detailSession(t, pool, admin)
	ids := identity.NewService(pool, nil, "")
	for _, target := range []string{"", id} {
		for _, change := range []string{"role='user'", "status='disabled'"} {
			router := chi.NewRouter()
			router.Use(ids.RequireAdmin, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					reviewExec(t, pool, ctx, "UPDATE users SET "+change+" WHERE id=$1", admin)
					next.ServeHTTP(w, r)
				})
			})
			s.RegisterAdmin(router)
			adminSaveRequest(t, router, cookie, target, `"1"`, resource.Object{"name": "越权"}, avatarImage(t, "png"), 404, "not_found")
			reviewExec(t, pool, ctx, `UPDATE users SET role='admin',status='active' WHERE id=$1`, admin)
		}
		bare := chi.NewRouter()
		s.RegisterAdmin(bare)
		adminSaveRequest(t, bare, cookie, target, `"1"`, resource.Object{"name": "越权", "actor_id": admin}, avatarImage(t, "png"), 404, "not_found")
	}
	var count int
	reviewQuery(t, pool, ctx, `SELECT count(*) FROM knowledge_bases WHERE name='越权' OR revision<>1`).Scan(&count)
	if count != 0 || storage.count() != 0 {
		t.Fatal("降权、停用或身份缺失后留下了写入结果")
	}
}

func TestAdminSaveWithoutCRUD(t *testing.T) {
	pool, admin := kbTestPool(t)
	s := NewService(resource.NewStore(pool), nil).WithStorage(&avatarStorage{files: map[string][]byte{}})
	assertNoCRUD(t)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	cookie := detailSession(t, pool, admin)
	created := adminSaveRequest(t, router, cookie, "", "", resource.Object{"name": "新建"}, avatarImage(t, "png"), 200, "")
	updated := adminSaveRequest(t, router, cookie, created.String("id"), `"1"`, resource.Object{"name": "更名"}, nil, 200, "")
	if created["avatar_path"] == nil || updated["avatar_path"] != created["avatar_path"] || updated.Int("revision") != 2 || updated["name"] != "更名" {
		t.Fatal("管理端写入仍依赖旧校验或持久化回调")
	}
}

func TestAdminSaveContract(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	cookie := detailSession(t, pool, admin)
	tag, model, other := resource.ID(), resource.ID(), resource.ID()
	seedEmbeddingModel(t, pool, admin, model)
	reviewExec(t, pool, ctx, `INSERT INTO tags(id,name,created_by_user_id) VALUES($1,'主题',$2)`, tag, admin)
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'成员','save@example.test')`, other)
	grants := []any{resource.Object{"user_id": other, "access_level": "read_write"}}
	in := resource.Object{"id": other, "actor_id": other, "owner_user_id": other, "ownership_type": "user", "name": "  系统  ", "description": "说明", "enabled": false, "embedding_model_id": other, "embedding_dimension": 8, "fusion_config": resource.Object{"k": 45}, "tag_ids": []string{tag, tag}, "grants": grants, "avatar_s3_key": "not-trusted"}
	item := adminSaveRequest(t, router, cookie, "", `"99"`, in, nil, 200, "")
	id := item.String("id")
	if id == "" || id == other || item.String("created_by_user_id") != admin || item["ownership_type"] != "system" || item["name"] != "系统" || item.Int("revision") != 1 || item["avatar_path"] != nil {
		t.Fatal("服务端未固定 ID、归属、操作人或名称")
	}
	check := func(o resource.Object) {
		t.Helper()
		if o["enabled"] != false || o["embedding_model_id"] != model || o.Int("embedding_dimension") != 3 || kbFusionConfig(o).K != 45 || o["description"] != "说明" || len(o["tags"].([]any)) != 1 || len(o["grants"].([]any)) != 1 {
			t.Fatal("模型绑定、融合配置、标签、授权或未提交字段出现变化")
		}
		if o["grants"].([]any)[0].(map[string]any)["access_level"] != "read_write" {
			t.Fatal("省略档位不能降级已有授权")
		}
	}
	check(item)
	adminSaveRequest(t, router, cookie, id, "", resource.Object{}, nil, 428, "precondition_required")
	adminSaveRequest(t, router, cookie, id, `"2"`, resource.Object{}, nil, 412, "revision_conflict")
	adminSaveRequest(t, router, cookie, resource.ID(), `"1"`, in, nil, 404, "not_found")
	for _, bad := range []resource.Object{{}, {"name": "  "}, {"name": strings.Repeat("库", 67)}, {"name": "错误授权", "grants": []any{resource.Object{"user_id": other}, resource.Object{"user_id": other}}}} {
		adminSaveRequest(t, router, cookie, id, `"1"`, bad, nil, 400, "invalid_request")
	}
	adminSaveRequest(t, router, cookie, id, `"1"`, resource.Object{"name": "错误融合", "fusion_config": resource.Object{"type": "unknown"}}, nil, 400, "invalid_fusion_config")
	adminSaveRequest(t, router, cookie, id, `"1"`, resource.Object{"name": "回滚", "tag_ids": nil, "grants": []any{}}, nil, 400, "tags_invalid")
	updated := adminSaveRequest(t, router, cookie, id, `"1"`, resource.Object{"name": "改名", "id": other, "embedding_model_id": nil, "embedding_dimension": 42}, nil, 200, "")
	check(updated)
	if updated["id"] != id || updated["name"] != "改名" || updated.Int("revision") != 2 {
		t.Fatal("更新目标或修订号错误")
	}
	check(adminSaveRequest(t, router, cookie, id, `"2"`, resource.Object{"name": "改名", "grants": []any{resource.Object{"user_id": other}}}, nil, 200, ""))
	cleared := adminSaveRequest(t, router, cookie, id, `"3"`, resource.Object{"name": "清空", "description": "  ", "tag_ids": []any{}, "grants": []any{}}, nil, 200, "")
	if cleared["description"] != "" || len(cleared["tags"].([]any)) != 0 || len(cleared["grants"].([]any)) != 0 || cleared.Int("revision") != 4 {
		t.Fatal("显式清空的字段或版本不符")
	}
	var saves, changes int
	reviewQuery(t, pool, ctx, `SELECT count(*) FILTER(WHERE action='save'),count(*) FILTER(WHERE action='grants') FROM audits WHERE target_type='kb' AND target_id=$1 AND actor_user_id=$2`, id, admin).Scan(&saves, &changes)
	if saves != 4 || changes != 2 {
		t.Fatalf("保存与授权审计次数错误：%d、%d", saves, changes)
	}
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='user' WHERE id=$1`, id)
	adminSaveRequest(t, router, cookie, id, `"4"`, resource.Object{"name": "覆盖"}, nil, 400, "invalid_request")
}

func TestAdminSaveRollback(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	storage := &avatarStorage{files: map[string][]byte{}}
	s := NewService(resource.NewStore(pool), nil).WithStorage(storage)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	cookie := detailSession(t, pool, admin)
	before := adminSaveRequest(t, router, cookie, "", "", resource.Object{"name": "原名"}, avatarImage(t, "png"), 200, "")
	id := before.String("id")
	tag := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO tags(id,name,created_by_user_id) VALUES($1,'标签',$2)`, tag, admin)
	reviewExec(t, pool, ctx, `CREATE FUNCTION reject_save_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'save rejected'; END $$`)
	reviewExec(t, pool, ctx, `CREATE CONSTRAINT TRIGGER reject_save_commit AFTER INSERT ON audits DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.action='save') EXECUTE FUNCTION reject_save_commit()`)
	for _, target := range []string{"", id} {
		changes := resource.Object{"name": "未提交", "tag_ids": []string{tag}, "grants": []any{resource.Object{"all_users": true}}}
		adminSaveRequest(t, router, cookie, target, `"1"`, changes, avatarImage(t, "jpeg"), 500, "resource_error")
		var clean bool
		reviewQuery(t, pool, ctx, `SELECT (SELECT count(*) FROM knowledge_bases)=1 AND NOT EXISTS(SELECT 1 FROM resource_tags WHERE resource_type='kb') AND NOT EXISTS(SELECT 1 FROM resource_access_grants WHERE resource_type='kb') AND (SELECT count(*) FROM audits WHERE target_type='kb')=1`).Scan(&clean)
		item, err := s.Get(ctx, id)
		if err != nil || !clean || item.Int("revision") != 1 || item["name"] != "原名" || item["avatar_path"] != before["avatar_path"] || storage.count() != 1 {
			t.Fatal("提交失败未回滚主记录、关联、审计或暂存头像")
		}
	}
	reviewExec(t, pool, ctx, `DROP TRIGGER reject_save_commit ON audits`)
	// 只破坏提交后的统计读取：已提交的头像仍被引用，不能误删。
	reviewExec(t, pool, ctx, `ALTER TABLE knowledge_base_learning_jobs RENAME TO unavailable_jobs`)
	adminSaveRequest(t, router, cookie, id, `"1"`, resource.Object{"name": "已提交"}, avatarImage(t, "jpeg"), 500, "resource_error")
	var key string
	reviewQuery(t, pool, ctx, `SELECT avatar_s3_key FROM knowledge_bases WHERE id=$1 AND revision=2 AND name='已提交'`, id).Scan(&key)
	if data, ok := storage.files[key]; !ok || !bytes.Equal(data, avatarImage(t, "jpeg")) {
		t.Fatal("响应回读失败不应删除已提交的头像")
	}
}

func TestAdminSaveOverride(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s, id, _ := seedLearningKB(t, pool, admin, OperationLearn, "pending")
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	cookie := detailSession(t, pool, admin)
	// 正式约束不允许创建 kb 绑定，只在隔离 schema 固定历史兼容分支。
	reviewExec(t, pool, ctx, `ALTER TABLE resource_import_bindings RENAME TO original_bindings`)
	reviewExec(t, pool, ctx, `CREATE TABLE resource_import_bindings AS SELECT * FROM original_bindings WITH NO DATA`)
	reviewExec(t, pool, ctx, `INSERT INTO resource_import_bindings(resource_type,resource_id,publisher,slug) VALUES('kb',$1,'fixture','fixture')`, id)
	adminSaveRequest(t, router, cookie, id, "", resource.Object{"enabled": true}, nil, 428, "precondition_required")
	adminSaveRequest(t, router, cookie, id, `"9"`, resource.Object{"enabled": true}, nil, 412, "revision_conflict")
	adminSaveRequest(t, router, cookie, id, `"1"`, resource.Object{"enabled": true}, nil, 400, "invalid_request")
	adminSaveRequest(t, router, cookie, id, `"1"`, resource.Object{"name": "图片"}, avatarImage(t, "png"), 409, "package_resource_read_only")
	for _, match := range []string{`"1"`, `"2"`} {
		item := adminSaveRequest(t, router, cookie, id, match, resource.Object{"name": "  本地  ", "description": "保留"}, nil, 200, "")
		if item["name"] != "本地" || item["description"] != "保留" || item.Int("revision") != 2 || item["origin"] != "package" {
			t.Fatal("受限覆盖或无变化版本不符")
		}
	}
	var count int
	reviewQuery(t, pool, ctx, `SELECT count(*) FROM audits WHERE target_id=$1 AND action='override'`, id).Scan(&count)
	if count != 1 {
		t.Fatal("未修改的覆盖不应追加审计")
	}
}
