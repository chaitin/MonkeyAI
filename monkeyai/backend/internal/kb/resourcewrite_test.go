package kb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestResourceNativeSave(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	// 未参与知识库存储的字段不能使写入依赖整个对象可序列化。
	assertNoCRUD(t)
	in := resource.Object{"name": "直接创建", "enabled": false, "unused": func() {}}
	item, err := s.saveWithAvatar(ctx, actor, "", "", in, nil)
	if err != nil || item.Bool("enabled") || item.Int("revision") != 1 {
		t.Fatalf("创建依赖多余字段或默认值错误：%v", err)
	}
	id := item.String("id")
	item, err = s.saveWithAvatar(ctx, actor, id, `"1"`, resource.Object{"name": "直接更新", "unused": func() {}}, nil)
	if err != nil || item.Bool("enabled") || item.String("name") != "直接更新" || item.Int("revision") != 2 {
		t.Fatalf("更新依赖多余字段或覆盖启停状态：%v", err)
	}
}

func TestResourceWriteSemantics(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	id, model := resource.ID(), resource.ID()
	seedEmbeddingModel(t, pool, actor, model)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	r := pgkb.New(tx)
	update := func(fields resource.Object) error {
		fields["id"] = id
		return saveTestResource(ctx, tx, fields, false)
	}
	check := func(rev int64, enabled bool) resource.Object {
		t.Helper()
		row, err := resourceObject(pgkb.Read(tx).Resource(ctx, id))
		if err != nil || row.Int("revision") != rev || row.Bool("enabled") != enabled || row.String("owner_user_id") != actor || row.String("created_by_user_id") != actor || row.String("ownership_type") != "system" {
			t.Fatalf("版本 %d 的状态或归属不符：%v", rev, err)
		}
		return row
	}
	if err := saveTestResource(ctx, tx, resource.Object{"id": id, "actor_id": actor, "name": "库'?$1", "description": "原说明", "embedding_model_id": model, "embedding_dimension": 3}, true); err != nil {
		t.Fatal(err)
	}
	row := check(1, true)
	if row.String("name") != "库'?$1" || kbFusionConfig(row).K != 60 || row.String("embedding_model_id") != model || row.Int("embedding_dimension") != 3 {
		t.Fatal("创建默认值或模型绑定不符")
	}
	if err := update(resource.Object{"name": "改名", "ownership_type": "user", "actor_id": resource.ID(), "avatar_s3_key": "不可修改"}); err != nil {
		t.Fatal(err)
	}
	row = check(2, true)
	if row.String("name") != "改名" || row.String("description") != "原说明" || row.String("embedding_model_id") != model || row.Int("embedding_dimension") != 3 || row.String("avatar_s3_key") != "" {
		t.Fatal("部分更新覆盖了未提交或不可写的字段")
	}
	config := resource.Object{"type": "weighted_rrf", "k": 42, "weights": resource.Object{"lexical": 0, "vector": 1}, "extra": true}
	if err := update(resource.Object{"description": "", "enabled": false, "embedding_model_id": nil, "embedding_dimension": "", "fusion_config": config}); err != nil {
		t.Fatal(err)
	}
	row = check(3, false)
	stored, ok := row["fusion_config"].(map[string]any)
	if !ok || stored["extra"] != true || kbFusionConfig(row).K != 42 || kbFusionConfig(row).Weights[ChannelLexical] != 0 || row["description"] != "" || row["embedding_model_id"] != nil || row["embedding_dimension"] != nil {
		t.Fatal("空值、零值或融合配置未原样保留")
	}
	if err := update(resource.Object{"embedding_model_id": model, "embedding_dimension": 3}); err != nil {
		t.Fatal(err)
	}
	if err := update(resource.Object{"embedding_dimension": nil}); err != nil {
		t.Fatal(err)
	}
	row = check(5, false)
	if row.String("embedding_model_id") != model || row["embedding_dimension"] != nil {
		t.Fatal("不能将停用维度解释为清空模型")
	}
	if err := update(resource.Object{"embedding_model_id": ""}); err != nil {
		t.Fatal(err)
	}
	if check(6, false)["embedding_model_id"] != nil {
		t.Fatal("空字符串未解除模型绑定")
	}
	if err := r.TouchResource(ctx, id); err != nil {
		t.Fatal(err)
	}
	check(7, false)
	if err := r.SetEnabled(ctx, &id, new(true)); err != nil {
		t.Fatal(err)
	}
	if check(8, true).String("name") != "改名" {
		t.Fatal("启停误写名称")
	}
	if err := r.SetEnabled(ctx, &id, new(false)); err != nil {
		t.Fatal(err)
	}
	check(9, false)
	if err := r.SetEnabled(ctx, &id, new(false)); err != nil {
		t.Fatal(err)
	}
	check(10, false)
	if err := update(resource.Object{}); err != nil {
		t.Fatal(err)
	}
	check(11, false)
	if err := update(resource.Object{"enabled": "true", "embedding_dimension": "3", "Name": "不可修改"}); err != nil {
		t.Fatal(err)
	}
	if row = check(12, true); row.Int("embedding_dimension") != 3 || row.String("name") != "改名" {
		t.Fatal("旧标量格式或精确字段名匹配不符")
	}
	if err := r.DeleteResource(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := resourceObject(pgkb.Read(tx).Resource(ctx, id)); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("删除后仍可读取：%v", err)
	}
	if err := r.TouchResource(ctx, id); err != nil {
		t.Fatalf("旧 exec 未命中不应报错：%v", err)
	}
	if err := saveTestResource(ctx, tx, resource.Object{"id": nil, "enabled": true}, false); err != nil {
		t.Fatalf("无匹配目标时更新不应报错：%v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteResource(ctx, id); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatalf("已结束事务不应另取连接：%v", err)
	}
	if err := pgkb.New(tx).SetEnabled(ctx, nil, new(false)); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatalf("无目标时也不能吞掉已关闭的事务错误：%v", err)
	}
}

func TestResourceWriteFailures(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	_, id, _ := seedLearningKB(t, pool, actor, OperationLearn, "pending")
	for _, tc := range []struct {
		field string
		value any
		code  string
	}{
		{"enabled", nil, "23502"}, {"name", nil, "23502"}, {"description", nil, "23502"}, {"embedding_dimension", 0, "23514"}, {"fusion_config", nil, "23514"},
	} {
		for _, op := range []string{"创建", "更新"} {
			t.Run(op+"/"+tc.field, func(t *testing.T) {
				tx, err := pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				fields := resource.Object{"id": id}
				if op == "创建" {
					fields = resource.Object{"id": resource.ID(), "name": "库", "description": "", "actor_id": actor}
				}
				fields[tc.field] = tc.value
				err = saveTestResource(ctx, tx, fields, op == "创建")
				var dbErr *pgconn.PgError
				if !errors.As(err, &dbErr) || dbErr.Code != tc.code {
					t.Fatalf("应保留数据库约束错误 %s", tc.code)
				}
			})
		}
	}
	s := NewService(resource.NewStore(pool), nil)
	if _, err := s.SetEnabled(ctx, actor, id, `"99"`, false); !errors.Is(err, resource.Conflict) {
		t.Fatalf("过期版本启停未拒绝：%v", err)
	}
	reviewExec(t, pool, ctx, `CREATE FUNCTION reject_kb_change() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'reject resource audit'; END $$`)
	reviewExec(t, pool, ctx, `CREATE TRIGGER reject_kb_change BEFORE INSERT ON audits FOR EACH ROW EXECUTE FUNCTION reject_kb_change()`)
	if _, err := s.SetEnabled(ctx, actor, id, `"1"`, false); err == nil {
		t.Fatal("必要审计失败却返回成功")
	}
	row, err := resourceObject(pgkb.Read(pool).Resource(ctx, id))
	if err != nil || row.Int("revision") != 1 || !row.Bool("enabled") {
		t.Fatal("失败启停没有回滚")
	}
	if reflect.TypeOf(pool).AssignableTo(reflect.TypeOf(pgkb.New).In(0)) {
		t.Fatal("连接池不能满足资源写入的事务参数")
	}
}

func TestResourceImportTransaction(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	model := resource.ID()
	seedEmbeddingModel(t, pool, actor, model)
	raw := importFixture(t, nil)
	p, err := ParseImportPackage(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	s := NewService(resource.NewStore(pool), nil).WithStorage(&avatarStorage{files: map[string][]byte{}})
	plan, err := s.PlanImport(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	created, err := s.ApplyImport(ctx, tx, p, actor, plan.PlanDigest)
	if err != nil {
		t.Fatal(err)
	}
	if len(created.Changes) == 0 {
		t.Fatal("未写入导入库")
	}
	id := created.Changes[0].KbID
	row, err := resourceObject(pgkb.Read(tx).Resource(ctx, id))
	if err != nil || row.String("embedding_model_id") != model || row.Int("embedding_dimension") != 3 || row.String("owner_user_id") != actor || row.String("ownership_type") != "system" || !row.Bool("enabled") {
		t.Fatalf("导入未复用上层事务、系统归属或模型绑定：%v", err)
	}
	var jobs int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM knowledge_base_learning_jobs WHERE kb_id=$1 AND embedding_model_id=$2 AND embedding_dimension=3`, id, model).Scan(&jobs); err != nil || jobs != created.Changes[0].Documents || jobs == 0 {
		t.Fatalf("学习任务未使用导入库的模型绑定：%v", err)
	}
	if _, err := resourceObject(pgkb.Read(pool).Resource(ctx, id)); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("上层提交前已发布导入库")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	reviewQuery(t, pool, ctx, `SELECT (SELECT count(*) FROM knowledge_bases WHERE id=$1)+(SELECT count(*) FROM knowledge_base_documents WHERE kb_id=$1)+(SELECT count(*) FROM knowledge_base_learning_jobs WHERE kb_id=$1)+(SELECT count(*) FROM audits WHERE target_id=$1)`, id).Scan(&count)
	if count != 0 {
		t.Fatal("回滚后遗留导入库、文档、任务或审计")
	}
}

func assertNoCRUD(t *testing.T) {
	t.Helper()
	typ := reflect.TypeFor[Service]()
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Type == reflect.TypeFor[*resource.CRUD]() {
			t.Fatal("知识库服务仍持有通用 CRUD")
		}
	}
}
func saveTestResource(ctx context.Context, tx pgx.Tx, fields resource.Object, create bool) error {
	p, err := resourcePatch(fields)
	if err != nil {
		return err
	}
	id := resourceText(fields, "id").Value
	if !create {
		return pgkb.New(tx).UpdateResource(ctx, id, p)
	}
	if p.FusionConfig == nil {
		p.FusionConfig, err = json.Marshal(defaultFusionConfig())
		if err != nil {
			return err
		}
	}
	return pgkb.CreateResource(ctx, tx, id, resourceText(fields, "actor_id").Value, "system", p)
}
