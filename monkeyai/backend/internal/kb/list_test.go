package kb

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func listGET(t *testing.T, pool *pgxpool.Pool, router http.Handler, user string) func(string, int) resource.Object {
	t.Helper()
	session := resource.ID()
	digest := sha256.Sum256([]byte(session))
	reviewExec(t, pool, t.Context(), `INSERT INTO browser_sessions(token_hash,user_id,authentication_method,expires_at) VALUES($1,$2,'password',now()+interval '1 hour')`, hex.EncodeToString(digest[:]), user)
	return func(query string, status int) resource.Object {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/kb?"+query, nil)
		r.AddCookie(&http.Cookie{Name: "monkeyai_session", Value: session})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("列表状态码 %d，预期 %d", w.Code, status)
		}
		var out resource.Object
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
}

func TestMemberListHTTP(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireBrowser)
	s.RegisterAgent(router)
	token := resource.ID()
	hash := sha256.Sum256([]byte(token))
	reviewExec(t, pool, ctx, `INSERT INTO browser_sessions(token_hash,user_id,authentication_method,expires_at) VALUES($1,$2,'password',now()+interval '1 hour')`, hex.EncodeToString(hash[:]), actor)
	get := func(path, match string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.AddCookie(&http.Cookie{Name: "monkeyai_session", Value: token})
		r.Header.Set("If-None-Match", match)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/kb?owner=mine&page=1&page_size=1", "/kb/tags"} {
		w := get(path, "")
		var body resource.Object
		etag := w.Header().Get("ETag")
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.String("version") == "" || etag != `"`+body.String("version")+`"` || w.Header().Get("Cache-Control") != "private, no-cache" {
			t.Fatalf("%s 缓存响应不符：%d", path, w.Code)
		}
		if cached := get(path, "W/"+etag); cached.Code != 304 || cached.Body.Len() != 0 || cached.Header().Get("ETag") != etag {
			t.Fatalf("%s 缓存命中后不应重复写响应", path)
		}
	}
	for _, path := range []string{"/kb?page=0", "/kb?owner=unknown"} {
		w := get(path, "*")
		var body struct {
			Error resource.Object `json:"error"`
		}
		if w.Code != 400 || w.Header().Get("ETag") != "" || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Error.String("code") == "" {
			t.Fatalf("%s 参数错误不应被缓存或重复写出：%d", path, w.Code)
		}
		if _, ok := body.Error["references"]; !ok {
			t.Fatal("错误响应应保留资源协议的 references 字段")
		}
	}
}

func TestResourceListSnapshot(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	a, b, tag := resource.ID(), resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,description,enabled,owner_user_id,created_by_user_id) VALUES($1,'A','',true,$3,$3),($2,'B','a%_? 中文',false,$3,$3)`, a, b, actor)
	reviewExec(t, pool, ctx, `INSERT INTO tags(id,name,created_by_user_id) VALUES($1,'标签',$2)`, tag, actor)
	reviewExec(t, pool, ctx, `INSERT INTO resource_tags(resource_type,resource_id,tag_id,assigned_by_user_id) VALUES('kb',$1,$2,$3)`, b, tag, actor)
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	q := pgkb.New(tx)
	list, err := q.ListResources(ctx)
	if err != nil || len(list) != 2 || list[0].ID != a || list[1].ID != b {
		t.Fatalf("列表顺序错误：%v", err)
	}
	// 同一快照应仍能按旧名称、标签和状态定位下一条记录。
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET name='Z', enabled=true WHERE id=$1`, b)
	f := kbstore.ResourceFilter{Ownership: "system", Search: "A%_? 中", Enabled: new(false), TagIDs: []string{tag, "bad"}, Cursor: a, Limit: 1}
	page, err := pgkb.Read(tx).PageResources(ctx, f)
	if err != nil || !reflect.DeepEqual(page, list[1:]) {
		t.Fatalf("筛选结果、字段或快照不符：%v", err)
	}
	page, err = pgkb.Read(pool).PageResources(ctx, f)
	if err != nil || page == nil || len(page) != 0 {
		t.Fatalf("新快照应为空数组：%v", err)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = q.ListResources(ctx); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatalf("关闭的读事务不能回到池：%v", err)
	}
}

func TestAdminList(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireAdmin)
	s.RegisterAdmin(router)
	get := listGET(t, pool, router, actor)
	a, b, c, d := "aaaaaaaa-1111-4111-8111-111111111111", "bbbbbbbb-2222-4222-8222-222222222222", resource.ID(), resource.ID()
	for _, row := range []struct {
		id, name, desc, owner string
		enabled               bool
	}{
		{b, "alpha", "说明", "user", false}, {a, "Alpha", "说明", "system", true}, {c, "Beta", "Case'S_%?中文", "system", false}, {d, "Delta", "Case'Sab?中文", "system", true},
	} {
		reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,description,ownership_type,enabled,owner_user_id,created_by_user_id,avatar_s3_key) VALUES($1,$2,$3,$4,$5,$6,$6,'test-avatar')`, row.id, row.name, row.desc, row.owner, row.enabled, actor)
	}
	first, second, deleted := resource.ID(), resource.ID(), resource.ID()
	for _, tag := range []string{first, second, deleted} {
		reviewExec(t, pool, ctx, `INSERT INTO tags(id,name,created_by_user_id) VALUES($1,$2,$3)`, tag, tag, actor)
	}
	for _, pair := range [][2]string{{a, first}, {a, second}, {b, second}, {c, deleted}} {
		reviewExec(t, pool, ctx, `INSERT INTO resource_tags(resource_type,resource_id,tag_id,assigned_by_user_id) VALUES('kb',$1,$2,$3)`, pair[0], pair[1], actor)
	}
	reviewExec(t, pool, ctx, `UPDATE tags SET deleted_at=now() WHERE id=$1`, deleted)
	reviewExec(t, pool, ctx, `INSERT INTO resource_tags(resource_type,resource_id,tag_id,assigned_by_user_id) VALUES('rule',$1,$2,$3)`, c, first, actor)
	for _, tc := range []struct {
		name, query, next string
		ids               []string
	}{
		{"默认", "", "", []string{a, b, c, d}}, {"同名首条", "limit=1", a, []string{a}},
		{"同名跨页", "limit=1&cursor=" + a, b, []string{b}}, {"末页", "limit=2&cursor=" + b, "", []string{c, d}},
		{"筛选外游标", "ownership_type=system&cursor=" + b + "&enabled=false", "", []string{c}},
		{"无效游标", "cursor=not-a-uuid", "", nil}, {"大小写严格", "cursor=" + strings.ToUpper(a), "", nil},
		{"不存在游标", "cursor=" + resource.ID(), "", nil}, {"空页", "cursor=" + d, "", nil},
		{"字面搜索", "q=" + url.QueryEscape("se's_%?中"), "", []string{c}}, {"名称", "q=ALpHa", "", []string{a, b}},
		{"多标签去重", "tag_id=" + first + "&tag_ids=" + first + "," + second, "", []string{a, b}},
		{"已删标签", "tag_id=" + deleted, "", nil}, {"未知标签", "tag_id=bad", "", nil},
		{"组合", "tag_id=" + first + "," + second + "&ownership_type=user&enabled=false&q=Alp", "", []string{b}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := get(tc.query, 200)
			items, ok := result["items"].([]any)
			if !ok || result["next_cursor"] != tc.next {
				t.Fatal("返回集合或下一页游标不符")
			}
			var ids []string
			for _, item := range items {
				row := item.(map[string]any)
				ids = append(ids, row["id"].(string))
				for _, k := range []string{"owner_user_id", "avatar_s3_key", "audit_reason"} {
					if _, ok := row[k]; ok {
						t.Fatalf("返回了内部字段 %s", k)
					}
				}
				for _, k := range []string{"user", "grants", "tags", "document_count", "index_job_summary", "origin", "avatar_path"} {
					if _, ok := row[k]; !ok {
						t.Fatalf("缺失列表字段 %s", k)
					}
				}
			}
			if !slices.Equal(ids, tc.ids) {
				t.Fatalf("顺序或可见范围不符：%v", ids)
			}
		})
	}
	for _, query := range []string{"limit=0", "limit=501", "limit=abc", "ownership_type=unknown", "enabled=0", "enabled=true&enabled=false"} {
		get(query, 400)
	}
	reviewExec(t, pool, ctx, `DELETE FROM knowledge_bases WHERE id=$1`, b)
	if items := get("cursor="+b, 200)["items"].([]any); len(items) != 0 {
		t.Fatal("已删除游标不能重新返回首页")
	}
}

func TestListWithoutCRUD(t *testing.T) {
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
	listGET(t, pool, bare, actor)("", 404)
	a := listGET(t, pool, admin, actor)("", 200)
	m := listGET(t, pool, member, actor)("", 200)
	if len(a["items"].([]any)) != 1 || m.Int("total_count") != 1 {
		t.Fatal("目录装配不完整")
	}
	if result, err := s.mcpListKnowledgeBases(ctx, actor, nil); err != nil || result["total_count"] != 1 {
		t.Fatalf("MCP 目录：%v", err)
	}
	if items, err := s.ListAccessible(ctx, actor); err != nil || len(items) != 1 || items[0]["document_count"] == nil {
		t.Fatalf("检索候选集：%v", err)
	}
	changed := chi.NewRouter()
	changed.Use(ids.RequireAdmin, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reviewExec(t, pool, r.Context(), `UPDATE users SET role='user' WHERE id=$1`, actor)
			next.ServeHTTP(w, r)
		})
	})
	s.RegisterAdmin(changed)
	listGET(t, pool, changed, actor)("", 404)
}

func TestMemberListVisibility(t *testing.T) {
	pool, other := kbTestPool(t)
	ctx := t.Context()
	actor, mine, shared, draft := resource.ID(), resource.ID(), resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'成员','reader@example.test')`, actor)
	for _, row := range []struct {
		id, name, owner string
		enabled         bool
	}{
		{resource.ID(), "A 未授权", other, true}, {resource.ID(), "B 已停用", actor, false}, {mine, "D 本人", actor, true}, {shared, "E 分享", other, true},
	} {
		reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,enabled,owner_user_id,created_by_user_id) VALUES($1,$2,'user',$3,$4,$4)`, row.id, row.name, row.enabled, row.owner)
	}
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_only',$3)`, shared, actor, other)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = resource.QueueDraft(ctx, tx, actor, "kb", draft, "create", resource.Object{"name": "C 草稿"}, resource.Object{"name": "草稿内容"}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	s := NewService(resource.NewStore(pool), nil)
	router := chi.NewRouter()
	router.Use(identity.NewService(pool, nil, "").RequireBrowser)
	s.RegisterAgent(router)
	get := listGET(t, pool, router, actor)
	for _, tc := range []struct {
		query, id string
		total     int64
	}{{"page=1", draft, 3}, {"page=2", mine, 3}, {"page=3", shared, 3}, {"owner=shared", shared, 1}, {"owner=mine", draft, 2}, {"q=本人", mine, 1}} {
		out := get(tc.query+"&page_size=1", 200)
		items := out["knowledge_bases"].([]any)
		if out.Int("total_count") != tc.total || len(items) != 1 || items[0].(map[string]any)["id"] != tc.id {
			t.Fatalf("授权、草稿或计数顺序不符：%s", tc.query)
		}
	}
	mcp, err := s.mcpListKnowledgeBases(ctx, actor, map[string]any{"page_size": 1})
	if err != nil || mcp["total_count"] != 2 || mcp["knowledge_bases"].([]resource.Object)[0].String("id") != mine {
		t.Fatalf("MCP 只能分页返回已发布的可见库：%v", err)
	}
	reviewExec(t, pool, ctx, `DELETE FROM resource_access_grants WHERE resource_type='kb' AND resource_id=$1`, shared)
	if got := get("owner=shared", 200); got.Int("total_count") != 0 || len(got["knowledge_bases"].([]any)) != 0 {
		t.Fatal("撤权后的新请求仍可见")
	}
	reviewExec(t, pool, ctx, `UPDATE users SET status='disabled' WHERE id=$1`, actor)
	page, err := s.cases.List(ctx, listInput{actor: actor, page: 1, size: 20, drafts: true})
	if err != nil || page["total_count"] != 0 || len(page["knowledge_bases"].([]resource.Object)) != 0 {
		t.Fatalf("停用账号不能从目录读取草稿：%v", err)
	}
}
