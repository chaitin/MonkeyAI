package kb

import (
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
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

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
	console.Use(ids.RequireAdmin)
	agent.Use(ids.RequireAgent, identity.RequireAccountResources)
	s.RegisterAdmin(console)
	s.RegisterAdmin(bare)
	s.RegisterAgent(agent)
	get := func(router http.Handler, actor, book string, status int) resource.Object {
		t.Helper()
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
		return out
	}
	legacy, err := s.GetDocument(ctx, docID)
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
		for _, name := range []string{"kb_get_document", "kb_read_document"} {
			if out, err := call(name, false); !errors.Is(err, resource.NotFound) || out != nil {
				t.Errorf("%s 缺少独立授权，预期隐藏文档，错误为 %v", name, err)
			}
		}
	}
	denied()
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_only',$3)`, kbID, actor, owner)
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
	err := pgkb.NewStore(pool).View(ctx, func(v kbstore.ReadView) error {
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
	if out, err := s.cases.GetDocument.Execute(ctx, in); out != nil || !errors.Is(err, resource.NotFound) {
		t.Fatalf("新请求未在读正文前拒绝：%v", err)
	}
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET enabled=true WHERE id=$1`, kbID)
	out, err := s.cases.GetDocument.Execute(ctx, in)
	if out != nil || err == nil || resource.AsError(err).Status != 500 || web.Cause(err) == err || strings.Contains(err.Error(), "content") {
		t.Fatalf("数据库故障应保留原因且对外隐藏：%v", err)
	}
}
