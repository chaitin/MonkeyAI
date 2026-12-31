package kb

import (
	"errors"
	"reflect"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestResourceProjection(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	id, model := resource.ID(), resource.ID()
	seedEmbeddingModel(t, pool, owner, model)
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases (id,name,description,ownership_type,owner_user_id,created_by_user_id,enabled,created_at,updated_at)
        VALUES($1,'测试_%','说明','user',$2,$2,false,'2026-12-29 00:00:00+00','2026-12-29 11:11:11.123400+08')`, id, owner)
	read := pgkb.Read(pool)
	compare := func() {
		t.Helper()
		var raw []byte
		reviewQuery(t, pool, ctx, `SELECT to_jsonb(k) FROM knowledge_bases k WHERE id=$1`, id).Scan(&raw)
		expected, err := resource.DecodeObject(raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := resourceObject(read.Resource(ctx, id))
		if err != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("单库字段、空值、数字或时间与原查询不同：%v", err)
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		locked, err := resourceObject(pgkb.New(tx).LockResource(ctx, id))
		if err != nil || !reflect.DeepEqual(locked, expected) {
			t.Fatalf("锁定投影与原查询不同：%v", err)
		}
	}
	compare()
	reviewExec(t, pool, ctx, `UPDATE knowledge_bases SET ownership_type='system',enabled=true,revision=7,embedding_model_id=$2,embedding_dimension=3,
        avatar_s3_key='test-avatar',fusion_config='{"type":"weighted_rrf","k":20,"weights":{"lexical":0.7,"vector":0.3},"extra":{"keep":true}}' WHERE id=$1`, id, model)
	compare()
	if _, err := resourceObject(read.Resource(ctx, resource.ID())); err != pgx.ErrNoRows {
		t.Fatalf("未命中应保留驱动错误：%v", err)
	}
	item, err := NewService(resource.NewStore(pool), nil).Get(ctx, id)
	if err != nil || item.String("avatar_path") == "" {
		t.Fatalf("头像展示路径缺失：%v", err)
	}
	if _, leak := item["avatar_s3_key"]; leak {
		t.Fatal("公开详情泄漏头像存储键")
	}
}

func TestResourceTransaction(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	_, id, _ := seedLearningKB(t, pool, owner, OperationLearn, "pending")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	q := pgkb.New(tx)
	if _, err := q.LockResource(ctx, resource.ID()); err != pgx.ErrNoRows {
		t.Fatalf("缺失目标锁定：%v", err)
	}
	if _, err := q.Resource(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "SELECT id FROM knowledge_bases WHERE id=$1 FOR UPDATE NOWAIT", id); err != nil {
		t.Fatalf("普通读不应加锁：%v", err)
	}
	if _, err := q.LockResourceState(ctx, id); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, "SELECT id FROM knowledge_bases WHERE id=$1 FOR UPDATE NOWAIT", id)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Fatalf("未持有库行锁：%v", err)
	}
	if _, err := tx.Exec(ctx, "UPDATE knowledge_bases SET revision=8,enabled=false WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	row, err := resourceObject(pgkb.Read(tx).Resource(ctx, id))
	if err != nil || row.Bool("enabled") || row.Int("revision") != 8 {
		t.Fatalf("回读未使用当前事务：%v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Resource(ctx, id); err != pgx.ErrTxClosed {
		t.Fatalf("关闭后读查询不能回到连接池：%v", err)
	}
	if _, err := q.LockResourceState(ctx, id); err != pgx.ErrTxClosed {
		t.Fatalf("关闭后行锁不能回到连接池：%v", err)
	}
	if _, ok := reflect.TypeFor[pgkb.View]().MethodByName("LockResource"); ok {
		t.Fatal("只读入口不能提供行锁")
	}
	reviewExec(t, pool, ctx, "ALTER TABLE knowledge_bases RENAME COLUMN avatar_s3_key TO unavailable_avatar")
	state, err := pgkb.Read(pool).ResourceState(ctx, id)
	if err != nil || !state.Enabled || state.Revision != 1 || state.EmbeddingModelID == nil || state.EmbeddingDimension == nil || *state.EmbeddingDimension != 3 {
		t.Fatalf("状态查询应独立于头像，且回滚后保留原值：%v", err)
	}
	if k, err := pgkb.Read(pool).KnowledgeBase(ctx, id); err != nil || k.ID != id || !k.Enabled {
		t.Fatalf("授权投影不应依赖头像：%v", err)
	}
}
