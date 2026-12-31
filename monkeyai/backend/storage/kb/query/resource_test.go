package query

import (
	"errors"
	"reflect"
	"testing"

	sb "github.com/huandu/go-sqlbuilder"
)

func TestResourceQueries(t *testing.T) {
	const id = "库'?_$1"
	const state = "id, ownership_type, owner_user_id, enabled, revision, embedding_model_id, embedding_dimension"
	const full = state + ", name, description, created_by_user_id, fusion_config, created_at, updated_at, avatar_s3_key"
	for _, tc := range []struct {
		flavor sb.Flavor
		arg    string
	}{{sb.PostgreSQL, "$1"}, {sb.MySQL, "?"}} {
		t.Run(tc.flavor.String(), func(t *testing.T) {
			ctx := t.Context()
			failure := errors.New("扫描失败")
			db := &documentDB{err: failure}
			q := New(db, tc.flavor)
			check := func(err error, columns, lock string) {
				t.Helper()
				want := "SELECT " + columns + " FROM knowledge_bases WHERE id = " + tc.arg + lock
				if err != failure || db.stmt != want || !reflect.DeepEqual(db.args, []any{id}) || db.ctx != ctx || db.calls != 1 {
					t.Fatalf("单库查询条件、绑定、调用次数或原始错误不符：%s %v", db.stmt, err)
				}
				db.calls = 0
			}
			_, err := q.Resource(ctx, id)
			check(err, full, "")
			_, err = q.LockResource(ctx, id)
			check(err, full, " FOR UPDATE")
			_, err = q.ResourceState(ctx, id)
			check(err, state, "")
			_, err = q.LockResourceState(ctx, id)
			check(err, state, " FOR UPDATE")
			_, err = q.KnowledgeBase(ctx, id)
			check(err, "id, ownership_type, owner_user_id, enabled", "")
		})
	}
}
