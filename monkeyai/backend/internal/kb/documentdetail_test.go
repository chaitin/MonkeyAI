package kb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/logging"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func TestDocumentDetailRegistration(t *testing.T) {
	for name, register := range map[string]func(*Service, chi.Router){
		"管理端":   (*Service).RegisterAdmin,
		"Agent": (*Service).RegisterAgent,
		"MCP":   func(s *Service, r chi.Router) { s.RegisterMCP(r, testMCPKeys{}) },
	} {
		t.Run(name, func(t *testing.T) {
			s := NewService(resource.NewStore(nil), nil)
			s.cases = UseCases{}
			defer func() {
				if recover() == nil {
					t.Fatal("未注册文档用例时应在路由装配阶段失败")
				}
			}()
			register(s, chi.NewRouter())
		})
	}
}

func TestDocumentDetailRoutes(t *testing.T) {
	pool, admin := kbTestPool(t)
	ctx := t.Context()
	owner, kbID, docID := resource.ID(), resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'库主','owner@example.test')`, owner)
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id) VALUES($1,'个人','user',$2,$2)`, kbID, owner)
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_base_documents(id,kb_id,title,content,file_type,storage_key,created_by_user_id,updated_by_user_id,content_updated_at,position)
		VALUES($1,$2,'标题','解析正文','pdf','private/key',$3,$3,now(),1.25)`, docID, kbID, owner)
	token := "mk_admin_" + strings.Repeat("x", 43)
	hash := sha256.Sum256([]byte(token))
	reviewExec(t, pool, ctx, `INSERT INTO admin_api_tokens(name,created_by,secret_hash,expires_at) VALUES('测试',$1,$2,now()+interval '1 hour')`, admin, hex.EncodeToString(hash[:]))
	hash = sha256.Sum256([]byte(admin))
	reviewExec(t, pool, ctx, `INSERT INTO browser_sessions(token_hash,user_id,authentication_method,expires_at) VALUES($1,$2,'password',now()+interval '1 hour')`, hex.EncodeToString(hash[:]), admin)
	for _, id := range []string{admin, owner} {
		hash := sha256.Sum256([]byte(id))
		reviewExec(t, pool, ctx, `WITH g AS (
			INSERT INTO oauth_grants(user_id,client_id,scopes,expires_at) VALUES($1,'monkeyai-desktop',ARRAY['account:ai-resources'],now()+interval '1 day') RETURNING id)
			INSERT INTO oauth_tokens(user_id,client_id,grant_id,access_token_hash,refresh_token_hash,access_expires_at,refresh_expires_at)
			SELECT $1,'monkeyai-desktop',id,$2,$3,now()+interval '1 hour',now()+interval '1 day' FROM g`, id, hex.EncodeToString(hash[:]), resource.ID())
	}
	s := NewService(resource.NewStore(pool), nil).WithPublicURL("https://kb.example.test")
	ids := identity.NewService(pool, nil, "")
	console, agent, bare := chi.NewRouter(), chi.NewRouter(), chi.NewRouter()
	var logs bytes.Buffer
	observe := web.New(logging.New(&logs, slog.LevelWarn)).Middleware
	console.Use(observe, ids.RequireAdmin)
	agent.Use(observe, ids.RequireAgent, identity.RequireAccountResources)
	s.RegisterAdmin(console)
	s.RegisterAdmin(bare)
	s.RegisterAgent(agent)
	get := func(router http.Handler, actor, book string, status int) resource.Object {
		t.Helper()
		logs.Reset()
		r := httptest.NewRequest("GET", "/kb/"+book+"/documents/"+docID+"?admin=true&actor="+owner, nil)
		if actor == token {
			r.Header.Set("X-MK-API-TOKEN", token)
		} else if router == agent {
			r.Header.Set("Authorization", "Bearer "+actor)
		} else {
			r.AddCookie(&http.Cookie{Name: "monkeyai_session", Value: actor})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("详情返回 %d，预期 %d", w.Code, status)
		}
		var out resource.Object
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if status >= 400 {
			failure, _ := out["error"].(map[string]any)
			want := map[int]string{404: "not_found", 500: "resource_error"}[status]
			if refs, present := failure["references"]; !present || refs != nil || failure["code"] != want {
				t.Fatalf("错误响应缺少 references 或错误码不是 %s", want)
			}
		}
		if status == 404 && book != kbID && len(book) == 36 {
			assertDetailLog(t, w, &logs, pgx.ErrNoRows.Error(), token)
		}
		if status == 500 {
			assertDetailLog(t, w, &logs, "读取文档超时 token=[REDACTED]", token)
		}
		return out
	}
	var raw []byte
	reviewQuery(t, pool, ctx, `SELECT to_jsonb(d) FROM knowledge_base_documents d WHERE d.id=$1`, docID).Scan(&raw)
	legacy, err := resource.DecodeObject(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{admin, token} {
		if got := get(console, actor, kbID, 200); !reflect.DeepEqual(got, publicDocument(legacy)) {
			t.Errorf("管理端详情字段变化：%v", got)
		}
	}
	if got := get(agent, owner, kbID, 200); !reflect.DeepEqual(got, s.agentDocument(legacy)) || got.String("content") != "" || got.String("url") == "" {
		t.Errorf("成员原件投影不符：%v", got)
	}
	for _, tc := range []struct {
		key  *string
		want bool
	}{
		{nil, false}, {new(""), false}, {new("   "), true}, {new("private/key"), true},
	} {
		reviewExec(t, pool, ctx, `UPDATE knowledge_base_documents SET storage_key=$1 WHERE id=$2`, tc.key, docID)
		got := get(agent, owner, kbID, 200)
		if _, leaked := got["storage_key"]; leaked || got["has_original"] != tc.want || (got.String("url") != "") != tc.want {
			t.Fatalf("原件键不应对外返回，原件标志及链接存在性应为 %t", tc.want)
		}
	}
	get(agent, admin, kbID, 404)
	other := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id) VALUES($1,'其他','user',$2,$2)`, other, owner)
	for _, wrong := range []string{other, resource.ID(), "invalid"} {
		get(agent, owner, wrong, 404)
		get(console, admin, wrong, 404)
	}
	get(console, admin, strings.ReplaceAll(kbID, "-", ""), 404)
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET enabled=false WHERE id=$1`, kbID)
	get(agent, owner, kbID, 404)
	get(console, admin, kbID, 200)
	get(bare, admin, kbID, 404)
	previous := s.cases
	s.cases = s.newUseCases(policy{store: failedDetailStore{errors.New("读取文档超时 token=" + token)}})
	get(console, token, kbID, 500)
	get(agent, owner, kbID, 500)
	s.cases = previous
	console = chi.NewRouter()
	console.Use(ids.RequireAdmin, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reviewExec(t, pool, ctx, `UPDATE users SET role='user' WHERE id=$1`, admin)
			next.ServeHTTP(w, r)
		})
	})
	s.RegisterAdmin(console)
	get(console, admin, kbID, 404)
}

type failedDetailStore struct{ err error }

func (s failedDetailStore) WithinEdit(context.Context, func(kbstore.EditTx) error) error {
	return s.err
}

func (s failedDetailStore) View(context.Context, func(kbstore.ReadView) error) error {
	return s.err
}

func TestDocumentDetailErrors(t *testing.T) {
	const key = "test-only-invocation-key"
	in := documentInput{actor: resource.ID(), kbID: resource.ID(), docID: resource.ID()}
	for _, tc := range []struct {
		name             string
		cause            error
		code, diagnostic string
	}{
		{"未命中", pgx.ErrNoRows, "kb_not_found", pgx.ErrNoRows.Error()},
		{"读取失败", errors.New("读取文档超时 token=" + key), "mcp_internal_error", "读取文档超时 token=[REDACTED]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewService(resource.NewStore(nil), nil)
			s.cases = s.newUseCases(policy{store: failedDetailStore{tc.cause}})
			_, err := s.cases.GetDocument(t.Context(), in)
			if !errors.Is(err, tc.cause) || web.Cause(err) != tc.cause {
				t.Errorf("业务错误未保留原始原因")
			}
			if tc.cause == pgx.ErrNoRows && !errors.Is(err, resource.NotFound) {
				t.Error("未命中应兼容资源未找到判断")
			}
			var logs bytes.Buffer
			router := chi.NewRouter()
			router.Use(web.New(logging.New(&logs, slog.LevelWarn)).Middleware)
			s.RegisterMCP(router, testMCPKeys{token: key, scope: "mcp:invoke", user: in.actor})
			params, err := json.Marshal(resource.Object{
				"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": resource.Object{"name": "kb_get_document", "arguments": resource.Object{
					"kb_id": in.kbID, "document_id": in.docID,
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("POST", "/mcp/kb", bytes.NewReader(params))
			r.Header.Set("Authorization", "Bearer "+key)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"isError":true`) || !strings.Contains(w.Body.String(), tc.code) {
				t.Fatalf("MCP 错误响应不兼容：%d", w.Code)
			}
			assertDetailLog(t, w, &logs, tc.diagnostic, key)
		})
	}
}

func assertDetailLog(t *testing.T, w *httptest.ResponseRecorder, logs *bytes.Buffer, diagnostic, secret string) {
	t.Helper()
	if strings.Contains(logs.String(), secret) || strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), strings.Split(diagnostic, " token=")[0]) {
		t.Fatal("日志泄漏凭据或响应泄漏底层异常")
	}
	id := w.Header().Get("X-Request-ID")
	count := 0
	dec := json.NewDecoder(logs)
	for dec.More() {
		var row resource.Object
		if err := dec.Decode(&row); err != nil {
			t.Fatal(err)
		}
		if row["error"] == diagnostic {
			if id == "" || row["request_id"] != id || row.String("trace_id") == "" {
				t.Fatal("原始异常缺少请求关联")
			}
			count++
		}
	}
	if count != 1 {
		t.Fatalf("原始异常记录次数为 %d，预期 1", count)
	}
}

func TestDocumentDetailIndependentAccess(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s, kbID, docID := seedLearningKB(t, pool, owner, OperationLearn, "learned")
	actor, expert := resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='user' WHERE id=$1`, kbID)
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'读者','reader@example.test')`, actor)
	reviewExec(t, pool, ctx, `INSERT INTO experts(id,name,description,prompt,ownership_type,created_by_user_id,owner_user_id) VALUES($1,'专家','','提示','user',$2,$2)`, expert, owner)
	reviewExec(t, pool, ctx, `INSERT INTO expert_knowledge_bases(expert_id,kb_id) VALUES($1,$2)`, expert, kbID)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('expert',$1,$2,'read_only',$3)`, expert, actor, owner)
	req, err := resource.ScopeRequest(httptest.NewRequest("POST", "/mcp/kb?expert_id="+expert, nil), s.store, actor)
	if err != nil {
		t.Fatal(err)
	}
	ctx = req.Context()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_base_chunks(kb_id,document_id,chunk_index,content,search_tokens,search_tsv)
		VALUES($1,$2,0,'old content','old content',to_tsvector('simple','old content'))`, kbID, docID)
	if result, err := s.SearchLearnedWithResponse(ctx, actor, SearchInput{Query: "content"}); err != nil || len(result.Items) != 1 || result.Items[0].String("document_id") != docID {
		t.Fatalf("有效委托应可检索：%v", err)
	}
	if page, err := s.mcpListKnowledgeBases(ctx, actor, nil); err != nil || page["total_count"] != 0 {
		t.Fatalf("专家检索委托不能扩大成员目录：%v", err)
	}
	if out, err := s.UpdateUserDocument(ctx, actor, docID, DocumentInput{KbID: kbID, Content: "委托不能用于写入", ExpectedRevision: 1}); out != nil || !errors.Is(err, resource.NotFound) {
		t.Fatalf("专家委托不能代替更新所需的本人授权：%v", err)
	}
	call := func(name string, include bool) (resource.Object, error) {
		t.Helper()
		args := resource.Object{"kb_id": kbID, "document_id": docID}
		if include {
			args["include_content"] = true
		}
		params, err := json.Marshal(resource.Object{"name": name, "arguments": args})
		if err != nil {
			t.Fatal(err)
		}
		result, err := s.callMCPTool(ctx, actor, params)
		if err != nil {
			return nil, err
		}
		return result["structuredContent"].(resource.Object), nil
	}
	denied := func() {
		t.Helper()
		if out, err := s.GetAccessibleDocument(ctx, actor, docID); out != nil || !errors.Is(err, resource.NotFound) {
			t.Fatalf("仅持文档 ID 不得借专家委托读取正文：%v", err)
		}
		if out, err := s.memberOriginal(ctx, actor, kbID, docID); out != nil || !errors.Is(err, resource.NotFound) {
			t.Fatalf("专家委托不得用于原件下载：%v", err)
		}
		for _, name := range []string{"kb_get_document", "kb_read_document"} {
			if out, err := call(name, false); !errors.Is(err, resource.NotFound) || out != nil {
				t.Errorf("%s 缺少独立授权，预期隐藏文档，错误为 %v", name, err)
			}
		}
	}
	denied()
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_only',$3)`, kbID, actor, owner)
	if page, err := s.mcpListKnowledgeBases(ctx, actor, nil); err != nil || page["total_count"] != 1 {
		t.Fatalf("独立授权应在成员目录中可见：%v", err)
	}
	got, err := call("kb_get_document", false)
	if _, present := got["content"]; err != nil || present || got.String("id") != docID {
		t.Fatalf("默认详情应省略正文：%v %v", got, err)
	}
	for _, name := range []string{"kb_get_document", "kb_read_document"} {
		if got, err := call(name, name == "kb_get_document"); err != nil || got.String("content") != "old content" {
			t.Fatalf("%s 独立授权读失败：%v %v", name, got, err)
		}
	}
	reviewExec(t, pool, ctx, `DELETE FROM resource_access_grants WHERE resource_type='kb' AND resource_id=$1`, kbID)
	denied()
	parent, child := resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO groups(id,name,parent_id) VALUES($1,'父组',NULL),($2,'子组',$1)`, parent, child)
	reviewExec(t, pool, ctx, `INSERT INTO group_users(group_id,user_id,assigned_by_user_id) VALUES($1,$2,$3)`, child, actor, owner)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,group_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_only',$3)`, kbID, parent, owner)
	if _, err := call("kb_get_document", true); err != nil {
		t.Fatal(err)
	}
	reviewExec(t, pool, ctx, `UPDATE group_users SET removed_at=now() WHERE user_id=$1`, actor)
	denied()
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='system' WHERE id=$1`, kbID)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,all_users,access_level,granted_by_user_id) VALUES('kb',$1,true,'read_only',$2)`, kbID, owner)
	if _, err := call("kb_get_document", true); err != nil {
		t.Fatal(err)
	}
	reviewExec(t, pool, ctx, `INSERT INTO settings(key,value,updated_by_user_id) VALUES('billing','{"charging_mode":"remote"}',$1) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, owner)
	denied()
	reviewExec(t, pool, ctx, `INSERT INTO user_identities(user_id,provider,issuer,provider_subject) VALUES($1,'baizhiyun','test','reader')`, actor)
	if _, err := call("kb_get_document", true); err != nil {
		t.Fatal(err)
	}
	reviewExec(t, pool, ctx, `UPDATE users SET status='disabled' WHERE id=$1`, actor)
	denied()
}

func TestDocumentDetailSnapshot(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s, kbID, docID := seedLearningKB(t, pool, owner, OperationLearn, "pending")
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='user' WHERE id=$1`, kbID)
	var reader kbstore.Reader
	err := catalogStore{pool}.View(ctx, func(v kbstore.ReadView) error {
		kb, err := v.KnowledgeBase(ctx, kbID)
		if err != nil {
			return err
		}
		if !kb.Enabled {
			t.Fatal("初始知识库应启用")
		}
		reviewExec(t, pool, ctx, `WITH revoked AS (UPDATE knowledge_bases SET enabled=false WHERE id=$1)
			UPDATE knowledge_base_documents SET content='新内容' WHERE id=$2`, kbID, docID)
		reader = v.Reader(kbID, docID)
		doc, err := reader.Document(ctx)
		if err == nil && doc.Content != "old content" {
			t.Error("读取了授权快照之后的正文")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Document(ctx); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatalf("快照结束后 Reader 仍可用：%v", err)
	}
	in := documentInput{actor: owner, kbID: kbID, docID: docID}
	// 仅限一次性测试 schema：使任何文档查询都失败，以区分拒绝和先取正文再过滤。
	reviewExec(t, pool, ctx, `ALTER TABLE knowledge_base_documents RENAME COLUMN content TO unavailable_content`)
	if out, err := s.cases.GetDocument(ctx, in); out != nil || !errors.Is(err, resource.NotFound) {
		t.Fatalf("新请求未在读正文前拒绝：%v", err)
	}
	if out, err := s.GetAccessibleDocument(ctx, owner, docID); out != nil || !errors.Is(err, resource.NotFound) {
		t.Fatalf("只持 ID 的成员路径应在读正文前拒绝：%v", err)
	}
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET enabled=true WHERE id=$1`, kbID)
	if out, err := s.memberOriginal(ctx, owner, kbID, docID); err != nil || out.String("id") != docID {
		t.Fatalf("获取原件元信息不应依赖正文：%v", err)
	}
	for _, bad := range []string{"", "invalid", strings.ReplaceAll(kbID, "-", "")} {
		if out, err := s.GetAccessibleDocumentInKB(ctx, owner, bad, docID); out != nil || !errors.Is(err, resource.NotFound) {
			t.Errorf("无效父库未隐藏：%v", err)
		}
	}
	out, err := s.cases.GetDocument(ctx, in)
	if out != nil || err == nil || resource.AsError(err).Status != 500 || web.Cause(err) == err || strings.Contains(err.Error(), "content") {
		t.Fatalf("数据库故障应保留原因且对外隐藏：%v", err)
	}
}
