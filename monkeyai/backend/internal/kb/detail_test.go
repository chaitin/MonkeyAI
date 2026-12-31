package kb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func detailSession(t *testing.T, pool *pgxpool.Pool, actor string) *http.Cookie {
	t.Helper()
	token := resource.ID()
	hash := sha256.Sum256([]byte(token))
	reviewExec(t, pool, t.Context(), `INSERT INTO browser_sessions(token_hash,user_id,authentication_method,expires_at) VALUES($1,$2,'password',now()+interval '1 hour')`, hex.EncodeToString(hash[:]), actor)
	return &http.Cookie{Name: "monkeyai_session", Value: token}
}

func detailGET(t *testing.T, pool *pgxpool.Pool, router http.Handler, actor string) func(string, int, string, string) resource.Object {
	t.Helper()
	cookie := detailSession(t, pool, actor)
	return func(id string, status int, etag, cache string) resource.Object {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/kb/"+id, nil)
		r.Header.Set("If-None-Match", "*")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var body resource.Object
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatalf("详情响应状态 %d，期望 %d", w.Code, status)
		}
		if w.Header().Get("ETag") != etag || w.Header().Get("Cache-Control") != cache {
			t.Fatalf("详情版本或缓存策略不符：%q %q", w.Header().Get("ETag"), w.Header().Get("Cache-Control"))
		}
		for _, key := range []string{"version", "owner_user_id", "avatar_s3_key"} {
			if _, ok := body[key]; ok {
				t.Fatalf("详情出现禁止返回的字段 %s", key)
			}
		}
		if strings.Contains(w.Body.String(), "private-key") {
			t.Fatal("详情泄漏存储键")
		}
		if status == 404 {
			e, _ := body["error"].(map[string]any)
			if ref, ok := e["references"]; !ok || ref != nil || e["code"] != "not_found" {
				t.Fatal("详情隐藏错误协议改变")
			}
		}
		return body
	}
}

func TestAdminDetailEnabled(t *testing.T) {
	pool, admin := kbTestPool(t)
	id := resource.ID()
	reviewExec(t, pool, t.Context(), `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id) VALUES($1,'系统','system',$2,$2)`, id, admin)
	s := NewService(resource.NewStore(pool), nil)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	cookie := detailSession(t, pool, admin)
	get := detailGET(t, pool, router, admin)
	const cache = "private, no-cache"
	patch := func(match string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPatch, "/kb/"+id+"/enabled", strings.NewReader(`{"enabled":false}`))
		req.Header.Set("If-Match", match)
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("启停响应 %d，期望 %d", w.Code, status)
		}
		return w
	}
	patch(`"999"`, 412)
	if !get(id, 200, `"1"`, cache).Bool("enabled") {
		t.Fatal("版本冲突仍修改了启用状态")
	}
	if patch(`"1"`, 200).Header().Get("ETag") != `"2"` || get(id, 200, `"2"`, cache)["enabled"] != false {
		t.Fatal("启停和详情版本不一致")
	}
}

func TestDetailSnapshot(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	id := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id,revision) VALUES($1,'旧名称','user',$2,$2,3)`, id, owner)
	before, err := s.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.cases.GetOwned(ctx, detailInput{actor: owner, id: id})
	if err != nil || !reflect.DeepEqual(got, before) {
		t.Fatal("拥有者读取与已发布详情不一致")
	}
	item, err := s.readItem(ctx, func(v catalogView) (resource.Object, error) {
		if _, err := ownedState(ctx, v, owner, id); err != nil {
			return nil, err
		}
		reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET name='新名称',revision=4 WHERE id=$1`, id)
		return readResource(ctx, v, id)
	})
	if err != nil || !reflect.DeepEqual(item, before) {
		t.Fatal("授权和详情读取不在同一快照")
	}
	if got, err := s.cases.GetEdit(ctx, detailInput{actor: owner, id: id}); err != nil || got.String("name") != "新名称" || got.Int("revision") != 4 {
		t.Fatal("新快照未读取最新修订号")
	}
	reviewExec(t, pool, ctx, `UPDATE users SET status='disabled' WHERE id=$1`, owner)
	for _, read := range []func(context.Context, detailInput) (resource.Object, error){s.cases.GetEdit, s.cases.GetOwned} {
		if item, err := read(ctx, detailInput{actor: owner, id: id}); item != nil || !errors.Is(err, resource.NotFound) {
			t.Fatal("停用账号仍能取得知识库详情")
		}
	}
}

func TestDetailWithoutCRUD(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	id := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id) VALUES($1,'个人','user',$2,$2)`, id, actor)
	s := NewService(resource.NewStore(pool), nil)
	ids := identity.NewService(pool, nil, "")
	admin, member, bare := chi.NewRouter(), chi.NewRouter(), chi.NewRouter()
	admin.Use(ids.RequireAdmin)
	member.Use(ids.RequireBrowser)
	s.RegisterAdmin(admin)
	s.RegisterAdmin(bare)
	s.RegisterAgent(member)
	assertNoCRUD(t)
	const cache = "private, no-cache"
	if detailGET(t, pool, admin, actor)(id, 200, `"1"`, cache)["index_job_summary"] == nil {
		t.Fatal("管理详情仍需通用装饰")
	}
	mine := detailGET(t, pool, member, actor)
	mine(id, 200, `"1"`, cache)
	detailGET(t, pool, bare, actor)(id, 404, "", "")
	if got, err := s.Get(ctx, id); err != nil || got.String("id") != id {
		t.Fatal("内部读取失败")
	}
	if got, err := s.cases.GetOwned(ctx, detailInput{actor: actor, id: " " + id + " "}); err != nil || got.String("id") != id {
		t.Fatal("拥有者回读失败")
	}
	if got, err := s.readMCPKnowledgeBase(ctx, actor, "kb_list_permissions", map[string]any{"kb_id": id}); err != nil || got.Int("revision") != 1 {
		t.Fatal("MCP 授权查询失败")
	}
	draft := resource.ID()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = resource.QueueDraft(ctx, tx, actor, "kb", draft, "create", resource.Object{"name": "待审"}, resource.Object{"name": "待审", "description": "草稿描述"}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	edit, _ := mine(draft, 200, "", "private, no-store")["draft"].(map[string]any)
	if edit["description"] != "草稿描述" {
		t.Fatal("草稿仍依赖通用字段配置")
	}
	grants := mine("permissions/list?kb_id="+draft, 200, "", "private, no-store")
	if !reflect.DeepEqual(grants["grants"], []any{}) || grants["revision"] != nil {
		t.Fatal("首份草稿授权列表应为空且没有正式版本")
	}
	demoted := chi.NewRouter()
	demoted.Use(ids.RequireAdmin, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reviewExec(t, pool, ctx, `UPDATE users SET role='user' WHERE id=$1`, actor)
			next.ServeHTTP(w, r)
		})
	})
	s.RegisterAdmin(demoted)
	detailGET(t, pool, demoted, actor)(id, 404, "", "")
}

func TestKBDetailRoutes(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	owner, reader, book, draft := resource.ID(), resource.ID(), resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'所有者','owner@example.test'),($2,'读者','reader@example.test')`, owner, reader)
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id,avatar_s3_key,revision) VALUES($1,'已发布','user',$2,$2,'private-key',7)`, book, owner)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_write',$3)`, book, reader, owner)
	ids := identity.NewService(pool, nil, "")
	management, member := chi.NewRouter(), chi.NewRouter()
	management.Use(ids.RequireAdmin)
	member.Use(ids.RequireBrowser)
	s.RegisterAdmin(management)
	s.RegisterAgent(member)
	getAdmin := detailGET(t, pool, management, admin)
	mine := detailGET(t, pool, member, owner)
	shared := detailGET(t, pool, member, reader)
	const revision = `"7"`
	const published = "private, no-cache"
	const editing = "private, no-store"
	a := getAdmin(book, 200, revision, published)
	if !strings.HasPrefix(a.String("avatar_path"), "/api/admin/v1/kb/") || a["grants"] == nil || a["index_job_summary"] == nil || a["document_count"] == nil || a["permissions"] != nil {
		t.Fatal("管理端详情投影错误")
	}
	m := mine(book, 200, revision, published)
	if !strings.HasPrefix(m.String("avatar_path"), "/api/v1/kb/") || m["grants"] == nil || m["permissions"] == nil || m["shared_users"] == nil {
		t.Fatal("拥有者详情投影错误")
	}
	if _, err := s.cases.GetOwned(ctx, detailInput{actor: reader, id: book}); !errors.Is(err, resource.NotFound) {
		t.Fatal("内容编辑者不能读取拥有者视图")
	}
	if _, err := s.cases.GetOwned(ctx, detailInput{actor: owner, id: resource.ID()}); !errors.Is(err, resource.NotFound) || !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("缺失的库必须同时保留隐藏错误和原始查询错误")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	for id, action := range map[string]string{book: "update", draft: "create"} {
		if _, err := resource.QueueDraft(ctx, tx, owner, "kb", id, action, resource.Object{"name": "待审"}, resource.Object{"name": "待审", "description": "", "_avatar_key": "private-key"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	first := mine(draft, 200, "", editing)
	if first["has_effective_content"] != false || first["enabled"] != false || first["revision"] != nil || first["pending_action"] != "create" {
		t.Fatal("首份草稿不应具备已发布版本")
	}
	if _, err := s.cases.GetOwned(ctx, detailInput{actor: owner, id: draft}); !errors.Is(err, resource.NotFound) {
		t.Fatal("未发布的草稿不能用于执行")
	}
	shared(draft, 404, "", "")
	shared("permissions/list?kb_id="+draft, 404, "", "")
	getAdmin(draft, 404, "", "")
	updated := mine(book, 200, revision, editing)
	for id, want := range map[string]resource.Object{book: updated, draft: first} {
		item, err := s.cases.GetEdit(ctx, detailInput{actor: owner, id: id})
		encoded, encodeErr := json.Marshal(item)
		var got resource.Object
		if err != nil || encodeErr != nil || json.Unmarshal(encoded, &got) != nil || !reflect.DeepEqual(want, got) {
			t.Fatal("编辑读取与 HTTP 详情字段不一致")
		}
	}
	edit, _ := updated["draft"].(map[string]any)
	if updated["name"] != "已发布" || updated["pending_action"] != "update" || edit["name"] != "待审" || edit["description"] != "" || edit["avatar_configured"] != true {
		t.Fatal("编辑草稿未正确覆盖，或污染了已发布字段")
	}
	other := shared(book, 200, revision, published)
	if other["name"] != "已发布" || other["draft"] != nil || other["grants"] != nil || other["shared_users"] != nil || other["review_status"] != nil {
		t.Fatal("分享对象看到了拥有者字段或草稿")
	}
	if out := getAdmin(book, 200, revision, published); out["draft"] != nil || out["name"] != "已发布" {
		t.Fatal("管理详情读到了编辑草稿")
	}
	reviewExec(t, pool, ctx, `UPDATE approval_requests SET status='rejected',reason='需要修改' WHERE resource_id=$1`, book)
	if out := mine(book, 200, revision, editing); out["reason"] != "需要修改" || out["review_status"] != "rejected" || out["pending_action"] != nil {
		t.Fatal("拒绝原因或待审状态错误")
	}
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET enabled=false WHERE id=$1`, book)
	shared(book, 404, "", "")
	mine(book, 404, "", "")
	getAdmin(book, 200, revision, published)
	if _, err := s.cases.GetOwned(ctx, detailInput{actor: owner, id: book}); err != nil {
		t.Fatal("负责人应能管理自己停用的库")
	}
}
