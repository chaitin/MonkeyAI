package kb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/memberpolicy"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func memberSaveMode(t *testing.T, pool *pgxpool.Pool, actor, mode string) {
	t.Helper()
	policy := memberpolicy.Default()
	policy["kb"] = memberpolicy.Modes{Write: mode, Share: "allow"}
	data, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	reviewExec(t, pool, t.Context(), `INSERT INTO settings(key,value,updated_by_user_id) VALUES($1,$2,$3) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, memberpolicy.Key, data, actor)
}

func memberSaveHTTP(t *testing.T, router http.Handler, cookie *http.Cookie, id, match string, fields resource.Object, image []byte, status int, code string) resource.Object {
	t.Helper()
	method, path := http.MethodPost, "/kb"
	if id != "" {
		method, path = http.MethodPut, "/kb/"+id
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	body, kind := bytes.NewBuffer(raw), "application/json"
	if image != nil {
		body, kind = kbMultipart(t, string(raw), image)
	}
	r := httptest.NewRequest(method, path, body)
	r.AddCookie(cookie)
	r.Header.Set("Content-Type", kind)
	if match != "" {
		r.Header.Set("If-Match", match)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	var out resource.Object
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("成员保存 %s 返回 %d，期望 %d", method, w.Code, status)
	}
	if status >= 400 {
		e, _ := out["error"].(map[string]any)
		if ref, ok := e["references"]; !ok || ref != nil || e["code"] != code || w.Header().Get("ETag") != "" {
			t.Fatalf("错误协议不符，期望 %s，实际 %v", code, e["code"])
		}
		return nil
	}
	for _, k := range []string{"owner_user_id", "avatar_s3_key", "_avatar_key", "_match", "version", "actor_id"} {
		if _, ok := out[k]; ok {
			t.Fatalf("成员保存泄漏字段 %s", k)
		}
	}
	if status == 202 {
		if !resource.Pending(out) || out["resource_id"] != out["id"] || out.String("approval_id") == "" || out["waiting_for_content"] != false || out["revision"] != nil || out["draft"] != nil || w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "" {
			t.Fatal("待审回执不能冒充已发布版本")
		}
	} else if w.Header().Get("ETag") != fmt.Sprintf(`"%v"`, out["revision"]) || w.Header().Get("Cache-Control") != "private, no-cache" || out["permissions"] == nil || out["ownership_type"] != "user" {
		t.Fatal("正式保存响应缺少权限或版本")
	}
	return out
}

func TestMemberSaveLocks(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	input := resource.Object{"name": "初始", "avatar": "不能指定对象键"}
	created, err := s.CreateUserKB(ctx, actor, input)
	if err != nil {
		t.Fatal(err)
	}
	if input["avatar"] == nil {
		t.Error("创建修改了调用方的原始输入")
	}
	id := created.String("id")
	other := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id) VALUES($1,'另一库','user',$2,$2)`, other, actor)
	in := memberSaveInput{actor: actor, id: id, match: `"1"`, fields: resource.Object{"name": "新名称", "id": other}}
	var saved pgkb.SaveWriter
	err = catalogStore{pool}.WithinMemberSave(ctx, func(tx memberTx) error {
		plan, err := authorizeMemberSave(ctx, tx, in)
		if err != nil {
			return err
		}
		saved = plan.writer
		if _, ok := plan.tags.(relationWriter); ok {
			t.Fatal("个人标签写入不能获得管理授权能力")
		}
		if _, err := tx.LockContent(ctx, actor, other, false); !errors.Is(err, resource.Conflict) {
			t.Fatal("个人写入不能重新绑定目标")
		}
		if _, ok := saved.(interface {
			SaveGrants(context.Context, any) error
		}); ok {
			t.Fatal("个人写目标不应暴露管理授权能力")
		}
		var available bool
		reviewQuery(t, pool, ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('member-review:' || $1::text,0))`, actor).Scan(&available)
		if available {
			t.Fatal("个人保存没有持有审批所有者锁")
		}
		for _, probe := range []struct{ query, arg string }{
			{`SELECT id FROM users WHERE id=$1 FOR UPDATE NOWAIT`, actor},
			{`SELECT id FROM knowledge_bases WHERE id=$1 FOR UPDATE NOWAIT`, id},
		} {
			_, err := pool.Exec(ctx, probe.query, probe.arg)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
				t.Fatal("保存期间账号或目标行未锁定")
			}
		}
		in.id = other
		if err := writeMemberSave(ctx, plan, in); err != nil {
			return err
		}
		_, err = finishMemberSave(ctx, tx, plan)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = saved.SetAvatar(ctx, "stale"); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatal("事务结束后写目标仍然有效")
	}
	if item, err := s.Get(ctx, other); err != nil || item.Int("revision") != 1 || item["name"] != "另一库" {
		t.Fatal("个人命令改写了其他库")
	}
	if item, err := s.Get(ctx, id); err != nil || item.Int("revision") != 2 || item["name"] != "新名称" {
		t.Fatal("个人命令未写入真实目标")
	}
	reviewExec(t, pool, ctx, `UPDATE users SET status='disabled' WHERE id=$1`, actor)
	if got, err := s.UpdateUserKB(ctx, actor, id, `"2"`, resource.Object{"name": "失权"}); got != nil || err == nil || resource.AsError(err).Status != 404 {
		t.Fatal("停用账号仍能更新个人库")
	}
}

func TestMemberSaveCommand(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	other := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'其他人','command@example.test')`, other)
	in := memberSaveInput{fields: resource.Object{"name": "  个人  ", "enabled": false, "ownership_type": "system", "_avatar_key": "fake", "grants": []any{resource.Object{"all_users": true}}}}
	if item, err := s.cases.SaveMember(ctx, in); item != nil || !errors.Is(err, resource.NotFound) {
		t.Fatal("空身份不能保存")
	}
	in.actor = owner
	item, err := s.cases.SaveMember(ctx, in)
	if err != nil || !item.Bool("enabled") || item["ownership_type"] != "user" || item["avatar_path"] != nil || item["name"] != "个人" || item.Int("revision") != 1 {
		t.Fatalf("独立个人命令创建失败：%v", err)
	}
	in.id, in.match = item.String("id"), `"1"`
	in.actor = other
	if got, err := s.cases.SaveMember(ctx, in); got != nil || !errors.Is(err, resource.NotFound) {
		t.Fatal("非所有者更新成功")
	}
	in.actor = owner
	memberSaveMode(t, pool, owner, "approval")
	in.fields = resource.Object{"description": "新说明"}
	got, err := s.cases.SaveMember(ctx, in)
	if err != nil || !resource.Pending(got) || got["has_effective_content"] != true || got["id"] != in.id {
		t.Fatalf("独立命令未正确提交更新草稿：%v", err)
	}
	view, err := s.cases.GetEdit(ctx, detailInput{actor: owner, id: in.id})
	if err != nil || view.Int("revision") != 1 || view["description"] == "新说明" {
		t.Fatal("审批前改变了正式版本")
	}
	memberSaveMode(t, pool, owner, "allow")
	in.fields = resource.Object{"name": "更名"}
	live, err := s.cases.SaveMember(ctx, in)
	if err != nil || live["description"] != "新说明" || live["name"] != "更名" || live.Int("revision") != 2 {
		t.Fatalf("直接更新未合并本人草稿：%v", err)
	}
}

func TestMemberSaveWithoutCRUD(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireBrowser)
	s.RegisterAgent(router)
	assertNoCRUD(t)
	cookie := detailSession(t, pool, admin)
	created := memberSaveHTTP(t, router, cookie, "", "", resource.Object{"name": "本人", "description": "保留"}, nil, 201, "")
	if created["description"] != "保留" {
		t.Fatal("仍依赖 CRUD 白名单")
	}
	updated, err := s.UpdateUserKB(ctx, admin, created.String("id"), `"1"`, resource.Object{"description": "更新"})
	if err != nil || updated["name"] != "本人" || updated.Int("revision") != 2 || updated["permissions"] != nil {
		t.Fatal("内部更新返回值改变")
	}
	raw, err := s.callMCPTool(ctx, admin, json.RawMessage(`{"name":"kb_create","arguments":{"name":"工具创建"}}`))
	if err != nil {
		t.Fatal(err)
	}
	id := raw["structuredContent"].(resource.Object).String("id")
	memberSaveMode(t, pool, admin, "approval")
	receipt, err := s.updateMCPKnowledgeBase(ctx, admin, map[string]any{"kb_id": id, "expected_revision": 1, "description": "待审"})
	if err != nil || !resource.Pending(receipt) || receipt["id"] != id || receipt["has_effective_content"] != true {
		t.Fatal("MCP 回读或待审更新仍依赖通用 CRUD")
	}
	if item, err := s.Get(ctx, id); err != nil || item["description"] == "待审" || item.Int("revision") != 1 {
		t.Fatal("MCP 待审修改污染正式内容")
	}
}

func TestMemberSaveConcurrent(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	initial, err := s.CreateUserKB(ctx, owner, resource.Object{"name": "原名"})
	if err != nil {
		t.Fatal(err)
	}
	id := initial.String("id")
	type result struct {
		item resource.Object
		err  error
	}
	submit := func(revision string) (result, result) {
		start := make(chan struct{})
		done := make(chan result, 2)
		for _, name := range []string{"甲", "乙"} {
			go func() {
				<-start
				out, err := s.UpdateUserKB(ctx, owner, id, revision, resource.Object{"name": name})
				done <- result{out, err}
			}()
		}
		close(start)
		return <-done, <-done
	}
	a, b := submit(`"1"`)
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || a.item.Int("revision") != 2 || !errors.Is(b.err, resource.Conflict) || b.item != nil {
		t.Fatal("并发直接保存只允许一个版本成功")
	}
	memberSaveMode(t, pool, owner, "approval")
	a, b = submit(`"2"`)
	if a.err != nil || b.err != nil || !resource.Pending(a.item) || !resource.Pending(b.item) || a.item.String("approval_id") == "" || a.item["approval_id"] != b.item["approval_id"] {
		t.Fatal("并发待审重提必须复用同一申请")
	}
	var ok bool
	reviewQuery(t, pool, ctx, `SELECT revision=2 AND (SELECT count(*) FROM approval_requests WHERE resource_id=$1 AND status='pending')=1 AND (SELECT count(*) FROM audits WHERE target_id=$1 AND action='save')=2 FROM knowledge_bases WHERE id=$1`, id).Scan(&ok)
	if !ok {
		t.Fatal("并发重提产生重复审批、正式写入或审计")
	}
}

func TestMemberSaveCommit(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	book, err := s.CreateUserKB(ctx, actor, resource.Object{"name": "初始"})
	if err != nil {
		t.Fatal(err)
	}
	id := book.String("id")
	memberSaveMode(t, pool, actor, "approval")
	reviewExec(t, pool, ctx, `CREATE FUNCTION reject_member_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'commit rejected'; END $$`)
	reviewExec(t, pool, ctx, `CREATE CONSTRAINT TRIGGER reject_member_commit AFTER INSERT OR UPDATE ON resource_drafts DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_member_commit()`)
	update := func() (resource.Object, error) {
		return s.UpdateUserKB(ctx, actor, id, `"1"`, resource.Object{"name": "变更"})
	}
	failed := func() {
		t.Helper()
		got, err := update()
		var dbErr *pgconn.PgError
		if got != nil || !errors.As(err, &dbErr) || dbErr.Message != "commit rejected" {
			t.Fatal("提交失败不得返回回执或丢失底层错误")
		}
	}
	failed()
	var ok bool
	reviewQuery(t, pool, ctx, `SELECT NOT EXISTS(SELECT 1 FROM approval_requests WHERE resource_id=$1) AND NOT EXISTS(SELECT 1 FROM resource_drafts WHERE resource_id=$1)`, id).Scan(&ok)
	if !ok {
		t.Fatal("失败提交留下审批单或草稿")
	}
	reviewExec(t, pool, ctx, `DROP TRIGGER reject_member_commit ON resource_drafts`)
	pending, err := update()
	if err != nil || !resource.Pending(pending) {
		t.Fatal("申请未创建")
	}
	memberSaveMode(t, pool, actor, "allow")
	reviewExec(t, pool, ctx, `CREATE CONSTRAINT TRIGGER reject_member_save AFTER INSERT ON audits DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_member_commit()`)
	failed()
	reviewQuery(t, pool, ctx, `SELECT EXISTS(SELECT 1 FROM knowledge_bases k JOIN resource_drafts d ON d.resource_id=k.id JOIN approval_requests a ON a.id=d.approval_id WHERE k.id=$1 AND k.revision=1 AND k.name='初始' AND a.id=$2 AND a.status='pending')`, id, pending.String("approval_id")).Scan(&ok)
	if !ok {
		t.Fatal("直接保存失败未恢复正式内容、待审单和草稿")
	}
}

func TestMemberSaveDraft(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	owner, other := resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'负责人','draft@example.test'),($2,'其他人','other@example.test')`, owner, other)
	store := resource.NewStore(pool)
	s := NewService(store, nil).WithStorage(&avatarStorage{files: map[string][]byte{}})
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireBrowser)
	s.RegisterAgent(router)
	mine := detailSession(t, pool, owner)
	memberSaveMode(t, pool, admin, "approval")
	initial := memberSaveHTTP(t, router, mine, "", "", resource.Object{"name": " 待审 ", "description": "保留", "enabled": false, "_match": "fake", "_avatar_key": "fake"}, avatarImage(t, "png"), 202, "")
	id, request := initial.String("id"), initial.String("approval_id")
	again := memberSaveHTTP(t, router, mine, id, "", resource.Object{"name": "改名"}, nil, 202, "")
	if again["id"] != id || again["approval_id"] != request || again["has_effective_content"] != false {
		t.Fatal("首版重提应沿用目标和待审单")
	}
	if _, err := s.UpdateUserKB(ctx, other, id, "", resource.Object{"name": "越权"}); err == nil {
		t.Fatal("非所有者改写了草稿")
	}
	var valid bool
	reviewQuery(t, pool, ctx, `SELECT d.payload->>'name'='改名' AND d.payload->>'description'='保留' AND d.payload->>'_match'='' AND d.payload->>'_avatar_key' LIKE 'knowledge-bases/avatars/%' AND NOT (d.payload ?| ARRAY['enabled','grants','owner_user_id','avatar','embedding_model_id']) AND NOT EXISTS(SELECT 1 FROM knowledge_bases WHERE id=$1) FROM resource_drafts d WHERE resource_type='kb' AND resource_id=$1`, id).Scan(&valid)
	if !valid {
		t.Fatal("首份草稿合并、头像打包或白名单错误")
	}
	pub := map[string]resource.Publish{"kb": s.PublishDraft}
	if _, err := store.Decide(ctx, admin, request, "approved", "", pub); err != nil {
		t.Fatal(err)
	}
	update := memberSaveHTTP(t, router, mine, id, `"1"`, resource.Object{"description": "", "tag_ids": []string{}}, nil, 202, "")
	if update["has_effective_content"] != true {
		t.Fatal("更新草稿应保留正式内容")
	}
	if _, err := store.Decide(ctx, admin, update.String("approval_id"), "rejected", "请补充", pub); err != nil {
		t.Fatal(err)
	}
	next := memberSaveHTTP(t, router, mine, id, `"1"`, resource.Object{"name": "新名"}, nil, 202, "")
	if next["approval_id"] == update["approval_id"] {
		t.Fatal("驳回后应生成新的审批单")
	}
	if book, err := s.Get(ctx, id); err != nil || book["name"] != "改名" || book["description"] != "保留" || book.Int("revision") != 1 {
		t.Fatal("待审或拒绝不应修改正式内容")
	}
	memberSaveMode(t, pool, admin, "allow")
	live := memberSaveHTTP(t, router, mine, id, `"1"`, resource.Object{"fusion_config": resource.Object{"k": 70}}, nil, 200, "")
	if live["name"] != "新名" || live["description"] != "" || live.Int("revision") != 2 || kbFusionConfig(live).K != 70 || live["avatar_path"] == nil {
		t.Fatal("切换为直接保存后草稿合并错误")
	}
	reviewQuery(t, pool, ctx, `SELECT status='rejected' AND NOT EXISTS(SELECT 1 FROM resource_drafts WHERE resource_id=$1) FROM approval_requests WHERE id=$2`, id, next.String("approval_id")).Scan(&valid)
	if !valid {
		t.Fatal("直接保存未关闭已有待审单和草稿")
	}
}

func TestMemberSaveContract(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	owner, other, tag, model := resource.ID(), resource.ID(), resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'成员','member@example.test'),($2,'编辑','editor@example.test')`, owner, other)
	reviewExec(t, pool, ctx, `INSERT INTO tags(id,name,created_by_user_id) VALUES($1,'标签',$2)`, tag, admin)
	seedEmbeddingModel(t, pool, admin, model)
	storage := &avatarStorage{files: map[string][]byte{}}
	s := NewService(resource.NewStore(pool), nil).WithStorage(storage)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireBrowser)
	s.RegisterAgent(router)
	mine, editor := detailSession(t, pool, owner), detailSession(t, pool, other)
	create := resource.Object{"name": "  个人库  ", "description": "说明", "id": other, "actor_id": other, "ownership_type": "system", "owner_user_id": other, "enabled": false, "grants": []any{resource.Object{"all_users": true}}, "embedding_model_id": other, "embedding_dimension": 123, "tag_ids": []string{tag}, "fusion_config": resource.Object{"k": 42}, "_avatar_key": "forged", "_match": "x"}
	item := memberSaveHTTP(t, router, mine, "", "", create, avatarImage(t, "png"), 201, "")
	id := item.String("id")
	if id == "" || id == other || item["name"] != "个人库" || !item.Bool("enabled") || item.Int("revision") != 1 || item["embedding_model_id"] != model || item.Int("embedding_dimension") != 3 || kbFusionConfig(item).K != 42 || len(item["tags"].([]any)) != 1 || len(item["grants"].([]any)) != 0 || !strings.HasPrefix(item.String("avatar_path"), "/api/v1/kb/") {
		t.Fatal("个人创建的归属、白名单、模型或头像不符")
	}
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_write',$3)`, id, other, owner)
	memberSaveHTTP(t, router, editor, id, `"1"`, create, nil, 404, "not_found")
	memberSaveHTTP(t, router, mine, id, "", create, nil, 428, "precondition_required")
	memberSaveHTTP(t, router, mine, id, `"2"`, create, nil, 412, "revision_conflict")
	memberSaveHTTP(t, router, mine, id, `"1"`, resource.Object{"tag_ids": nil}, avatarImage(t, "jpeg"), 400, "tags_invalid")
	if storage.count() != 1 {
		t.Fatal("回滚后暂存头像未清理")
	}
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET enabled=false WHERE id=$1`, id)
	item = memberSaveHTTP(t, router, mine, id, `"1"`, resource.Object{"description": "", "enabled": true, "grants": []any{}, "avatar_s3_key": "forged"}, nil, 200, "")
	if item["name"] != "个人库" || item["description"] != "" || item["enabled"] != false || item.Int("revision") != 2 || len(item["grants"].([]any)) != 1 || len(item["tags"].([]any)) != 1 || kbFusionConfig(item).K != 42 {
		t.Fatal("部分更新覆盖了未提交字段、授权或停用状态")
	}
	memberSaveMode(t, pool, admin, "deny")
	memberSaveHTTP(t, router, mine, id, `"2"`, create, avatarImage(t, "jpeg"), 403, "member_resource_denied")
	memberSaveHTTP(t, router, mine, "", "", create, nil, 403, "member_resource_denied")
	if storage.count() != 1 {
		t.Fatal("策略拒绝后留下了头像")
	}
}
