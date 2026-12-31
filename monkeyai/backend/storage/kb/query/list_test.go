package query

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

type listRows struct {
	ids              []string
	scanErr, iterErr error
	closed           int
}

func (r *listRows) Next() bool { return len(r.ids) > 0 }
func (r *listRows) Err() error { return r.iterErr }
func (r *listRows) Close()     { r.closed++ }
func (r *listRows) Scan(dst ...any) error {
	*dst[0].(*string) = r.ids[0]
	r.ids = r.ids[1:]
	if len(r.ids) == 0 {
		return r.scanErr
	}
	return nil
}

type listDB struct {
	documentDB
	rows *listRows
}

func (db *listDB) Query(ctx context.Context, stmt string, args ...any) (storage.Rows, error) {
	db.calls++
	db.ctx, db.stmt, db.args = ctx, stmt, args
	if db.err != nil {
		return nil, db.err
	}
	return db.rows, nil
}

func TestResourcePages(t *testing.T) {
	ctx := t.Context()
	const search = "Q'_%?$1"
	f := kbstore.ResourceFilter{Ownership: "user", Enabled: new(false), TagIDs: []string{"标签'", "?"}, Search: search, Cursor: "游标'$2", Limit: 21}
	for _, flavor := range []sb.Flavor{sb.PostgreSQL, sb.MySQL} {
		t.Run(flavor.String(), func(t *testing.T) {
			db := &listDB{rows: &listRows{ids: []string{"a", "b"}}}
			q := NewReads(db, flavor)
			items, err := q.PageResources(ctx, f)
			if err != nil || db.calls != 1 || db.ctx != ctx || db.rows.closed != 1 || len(items) != 2 || items[0].ID != "a" || items[1].ID != "b" {
				t.Fatalf("分页调用次数、关闭或扫描错误：%v", err)
			}
			want := []any{f.Ownership, false, "kb", f.TagIDs[0], f.TagIDs[1], search, search, f.Cursor, 21}
			if !reflect.DeepEqual(db.args, want) {
				t.Fatalf("绑定顺序或参数数量错误，实际 %d 项", len(db.args))
			}
			for _, s := range []string{"EXISTS (SELECT 1 FROM resource_tags", "tag.deleted_at IS NULL", "rt.resource_id = knowledge_bases.id", "(lower(name), id) > (SELECT lower(cursor_kb.name), cursor_kb.id", "ORDER BY lower(name), id LIMIT"} {
				if !strings.Contains(db.stmt, s) {
					t.Errorf("缺少条件 %s：%s", s, db.stmt)
				}
			}
			for _, value := range []string{search, f.Cursor, f.TagIDs[0], "to_jsonb", "::jsonb"} {
				if strings.Contains(db.stmt, value) {
					t.Fatal("SQL 拼接了输入或使用 JSON 参数")
				}
			}
			if flavor == sb.PostgreSQL && (!strings.HasSuffix(db.stmt, "LIMIT $9") || strings.Contains(db.stmt, "?") || !strings.Contains(db.stmt, "CAST(cursor_kb.id AS TEXT)")) {
				t.Fatalf("PG 占位符或游标错误：%s", db.stmt)
			}
			if flavor == sb.MySQL && (strings.Count(db.stmt, "?") != 9 || strings.Contains(db.stmt, "$") || strings.Contains(db.stmt, " AS TEXT")) {
				t.Fatalf("MySQL 占位符或游标错误：%s", db.stmt)
			}
			db.rows = &listRows{}
			items, err = New(db, flavor).ListResources(ctx)
			if err != nil || items == nil || len(items) != 0 || len(db.args) != 0 || db.rows.closed != 1 || db.stmt != "SELECT "+resourceColumns+" FROM knowledge_bases ORDER BY lower(name), id" {
				t.Fatalf("无筛选列表不符：%s %v", db.stmt, err)
			}
			if _, err = q.PageResources(ctx, kbstore.ResourceFilter{TagIDs: []string{}, Limit: 1}); err != nil || !strings.Contains(db.stmt, "0 = 1") {
				t.Fatal("显式空标签集合不能扩大为全部")
			}
		})
	}
}

func TestResourceRowsFailures(t *testing.T) {
	fail := errors.New("读取失败")
	for _, tc := range []struct {
		name              string
		query, scan, iter error
		closed            int
	}{
		{"查询", fail, nil, nil, 0}, {"第二行扫描", nil, fail, nil, 1}, {"迭代", nil, nil, fail, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &listDB{rows: &listRows{ids: []string{"a", "b"}, scanErr: tc.scan, iterErr: tc.iter}}
			db.err = tc.query
			items, err := NewReads(db, sb.PostgreSQL).ListResources(t.Context())
			if items != nil || err != fail || db.rows.closed != tc.closed || db.calls != 1 {
				t.Fatal("失败不能返回部分记录、吞错、重试或泄漏结果集")
			}
		})
	}
}
