package kb

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type accessTrace struct{ grants, bindings atomic.Int32 }

func (c *accessTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "FROM effective_resource_grants r") && strings.Contains(d.SQL, "user_groups") && !strings.Contains(d.SQL, "-- name: HasAccess") {
		c.grants.Add(1)
	}
	if strings.Contains(d.SQL, "FROM expert_knowledge_bases") {
		c.bindings.Add(1)
	}
	return ctx
}
func (*accessTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestViewBinding(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	var saved catalogView
	err := catalogStore{pool}.Snapshot(ctx, func(v catalogView) error {
		saved = v
		if active, err := v.ActorActive(ctx, actor); err != nil || !active {
			t.Fatal("未读到初始账号状态")
		}
		reviewExec(t, pool, ctx, `UPDATE users SET status='disabled' WHERE id=$1`, actor)
		if ok, err := v.CanUseSystem(ctx, actor); err != nil || !ok {
			t.Fatal("系统准入脱离了账号查询的快照")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saved.ActorActive(ctx, actor); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatal("快照结束后授权查询仍然可用")
	}
	if _, err := saved.CanUseSystem(ctx, actor); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatal("快照结束后系统准入查询仍然可用")
	}
	if ok, err := bindView(pool).CanUseSystem(ctx, actor); err != nil || ok {
		t.Fatal("新读取未看到停用")
	}
}

func TestSearchAccessRecheck(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	source, expert, book, own := resource.ID(), resource.ID(), resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'来源','source@example.test')`, source)
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id) VALUES($1,'系统','system',$2,$2),($3,'本人','user',$2,$2)`, book, actor, own)
	reviewExec(t, pool, ctx, `INSERT INTO experts(id,name,description,prompt,ownership_type,created_by_user_id,owner_user_id) VALUES($1,'专家','','提示','user',$2,$2)`, expert, source)
	reviewExec(t, pool, ctx, `INSERT INTO expert_knowledge_bases(expert_id,kb_id) VALUES($1,$2)`, expert, book)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('expert',$1,$2,'read_only',$3),('kb',$4,$3,'read_write',$2)`, expert, actor, source, book)
	s := NewService(resource.NewStore(pool), nil)
	req, err := resource.ScopeRequest(httptest.NewRequest("POST", "/mcp/kb?expert_id="+expert, nil), s.store, actor)
	if err != nil {
		t.Fatal(err)
	}
	scoped := req.Context()
	check := func(want bool) {
		t.Helper()
		err := s.recheckSearch(scoped, actor, []string{own, book})
		if want && err != nil || !want && !errors.Is(err, resource.NotFound) {
			t.Fatalf("检索返回前复核不符：%v", err)
		}
	}
	check(true)
	reviewExec(t, pool, ctx, `WITH req AS (
		INSERT INTO approval_requests(requester_id,action,resource_type,resource_id,summary)
		VALUES($1,'create','kb',$2,'{}') RETURNING id
	) INSERT INTO resource_drafts(resource_type,resource_id,owner_id,approval_id,payload)
	SELECT 'kb',$2,$1,id,'{}' FROM req`, actor, book)
	check(false)
	reviewExec(t, pool, ctx, `DELETE FROM resource_drafts WHERE resource_type='kb' AND resource_id=$1`, book)
	check(true)
	if err := s.recheckSearch(ctx, actor, []string{book}); !errors.Is(err, resource.NotFound) {
		t.Fatal("普通入口不能借用委托")
	}
	if err := s.recheckSearch(scoped, source, []string{book}); !errors.Is(err, resource.NotFound) {
		t.Fatal("不能跨账号使用专家上下文")
	}
	if err := s.recheckSearch(scoped, actor, []string{own, resource.ID()}); !errors.Is(err, resource.NotFound) {
		t.Fatal("部分命中不能返回结果")
	}
	reviewExec(t, pool, ctx, `DELETE FROM resource_access_grants WHERE resource_type='kb' AND resource_id=$1`, book)
	check(false)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_write',$2)`, book, actor)
	check(true)
	reviewExec(t, pool, ctx, `DELETE FROM resource_access_grants WHERE resource_type='expert' AND resource_id=$1`, expert)
	check(false)
	if err := s.recheckSearch(ctx, actor, []string{book}); err != nil {
		t.Fatal("独立授权不应随专家撤权失效")
	}
	reviewExec(t, pool, ctx, `INSERT INTO settings(key,value,updated_by_user_id) VALUES('billing','{"charging_mode":"remote"}',$1) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, actor)
	if err := s.recheckSearch(ctx, actor, []string{book}); !errors.Is(err, resource.NotFound) {
		t.Fatal("系统准入失效后不能返回系统库")
	}
	if err := s.recheckSearch(ctx, actor, []string{own}); err != nil {
		t.Fatal("系统准入不应影响个人库")
	}
}

func TestAccessScope(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	actor, parent, child, expert := resource.ID(), resource.ID(), resource.ID(), resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO users(id,name,email) VALUES($1,'成员','scope@example.test')`, actor)
	reviewExec(t, pool, ctx, `INSERT INTO groups(id,name,parent_id) VALUES($1,'父组',NULL),($2,'子组',$1)`, parent, child)
	reviewExec(t, pool, ctx, `INSERT INTO group_users(group_id,user_id,assigned_by_user_id) VALUES($1,$2,$3)`, child, actor, owner)
	reviewExec(t, pool, ctx, `INSERT INTO experts(id,name,description,prompt,ownership_type,created_by_user_id,owner_user_id) VALUES($1,'专家','','提示','user',$2,$2)`, expert, owner)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('expert',$1,$2,'read_only',$3)`, expert, actor, owner)
	mine, shared, all, bound, other, disabled := resource.ID(), resource.ID(), resource.ID(), resource.ID(), resource.ID(), resource.ID()
	for _, id := range []string{mine, shared, all, bound, other, disabled} {
		own := owner
		if id == mine {
			own = actor
		}
		reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,ownership_type,enabled,owner_user_id,created_by_user_id) VALUES($1,$2,'user',$3,$4,$4)`, id, id, id != disabled, own)
	}
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_only',$3)`, shared, actor, owner)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,group_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_write',$3)`, shared, parent, owner)
	reviewExec(t, pool, ctx, `INSERT INTO resource_access_grants(resource_type,resource_id,all_users,access_level,granted_by_user_id) VALUES('kb',$1,true,'read_only',$2)`, all, owner)
	reviewExec(t, pool, ctx, `INSERT INTO expert_knowledge_bases(expert_id,kb_id) VALUES($1,$2),($1,$3),($1,$4)`, expert, bound, shared, disabled)
	trace := new(accessTrace)
	config := pool.Config()
	config.ConnConfig.Tracer = trace
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	s := NewService(resource.NewStore(db), nil)
	req, err := resource.ScopeRequest(httptest.NewRequest("POST", "/mcp/kb?expert_id="+expert, nil), s.store, actor)
	if err != nil {
		t.Fatal(err)
	}
	ctx = req.Context()
	check := func(search bool, want map[string]string) {
		t.Helper()
		trace.grants.Store(0)
		trace.bindings.Store(0)
		result, err := s.readList(ctx, listInput{actor: actor}, search)
		if err != nil || len(result.items) != len(want) {
			t.Fatalf("授权结果数量=%d 预期=%d，错误=%v", len(result.items), len(want), err)
		}
		t.Logf("授权往返：检索=%t，库授权=%d，专家绑定=%d", search, trace.grants.Load(), trace.bindings.Load())
		if len(want) > 0 && (trace.grants.Load() != 1 || search && trace.bindings.Load() != 1 || !search && trace.bindings.Load() != 0) {
			t.Fatal("相同主体的候选库未按批次授权")
		}
		for _, item := range result.items {
			id := item.String("id")
			p := item["permissions"].(Permissions)
			if !p.CanRead || p.EffectiveAccessLevel != want[id] || p.CanWriteContent != (want[id] == "read_write") || p.CanManagePermissions != (id == mine) {
				t.Fatal("授权来源、档位或管理能力不符")
			}
			singleCtx := ctx
			if !search {
				singleCtx = t.Context()
			}
			one, err := s.GetAccessible(singleCtx, id, actor)
			if err != nil || one["permissions"] != p {
				t.Fatalf("列表和单项权限不一致：%v", err)
			}
		}
	}
	check(false, map[string]string{mine: "read_write", shared: "read_write", all: "read_only"})
	check(true, map[string]string{mine: "read_write", shared: "read_write", all: "read_only", bound: "read_only"})
	if item, err := s.cases.GetEdit(ctx, detailInput{actor: actor, id: bound}); item != nil || !errors.Is(err, resource.NotFound) {
		t.Fatal("专家委托不能用于编辑视图")
	}
	err = catalogStore{db}.Snapshot(ctx, func(v catalogView) error {
		ids := []string{shared, all, other, shared}
		levels, err := v.Grants(ctx, actor, ids)
		if err != nil || len(levels) != 2 || levels[shared] != 2 || levels[all] != 1 {
			t.Fatalf("批量授权不符：%v", err)
		}
		bindings, err := v.ExpertBindings(ctx, expert, ids)
		if err != nil || len(bindings) != 1 || !bindings[shared] {
			t.Fatalf("绑定查询超出范围或缺少目标：%v", err)
		}
		for _, id := range ids {
			if one, err := v.ContentAccess(ctx, actor, id); err != nil || one != levels[id] {
				t.Fatalf("同一快照下单项与批量不一致：%v", err)
			}
		}
		if level, err := v.ContentAccess(ctx, actor, shared); err != nil || level != 2 {
			t.Fatal("未取最高授权")
		}
		reviewExec(t, pool, ctx, `UPDATE group_users SET removed_at=now() WHERE user_id=$1`, actor)
		level, err := v.ContentAccess(ctx, actor, shared)
		if err != nil || level != 2 {
			t.Fatal("同一快照不应看到后续退组")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reviewExec(t, pool, ctx, `DELETE FROM expert_knowledge_bases WHERE kb_id=$1`, bound)
	check(true, map[string]string{mine: "read_write", shared: "read_only", all: "read_only"})
	if _, err := s.GetAccessible(ctx, bound, actor); !errors.Is(err, resource.NotFound) {
		t.Fatal("解绑后仍能访问")
	}
	reviewExec(t, pool, ctx, `UPDATE users SET status='disabled' WHERE id=$1`, actor)
	check(true, nil)
}
