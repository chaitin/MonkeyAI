package query

import (
	"errors"
	"strings"
	"testing"

	sb "github.com/huandu/go-sqlbuilder"
)

func TestAccessQueries(t *testing.T) {
	ctx := t.Context()
	const actor, expert = "成员' OR ?", "专家' $1"
	for _, flavor := range []sb.Flavor{sb.PostgreSQL, sb.MySQL} {
		t.Run(flavor.String(), func(t *testing.T) {
			db := &listDB{rows: &listRows{}}
			q := NewReads(db, flavor)
			if grants, err := q.Grants(ctx, actor, nil); err != nil || len(grants) != 0 || db.calls != 0 {
				t.Fatal("空授权范围不应执行查询")
			}
			if bindings, err := q.ExpertBindings(ctx, expert, []string{}); err != nil || len(bindings) != 0 || db.calls != 0 {
				t.Fatal("空绑定范围不应执行查询")
			}
			ids := []string{"a'", "b?"}
			check := func(calls int, parts ...string) {
				t.Helper()
				if db.ctx != ctx || db.calls != calls || db.rows.closed != 1 {
					t.Fatal("执行次数或结果集关闭错误")
				}
				for _, part := range parts {
					if !strings.Contains(db.stmt, part) {
						t.Errorf("缺少条件 %s", part)
					}
				}
				for _, raw := range []string{actor, expert, ids[0], ids[1]} {
					if strings.Contains(db.stmt, raw) {
						t.Fatal("SQL 拼接了输入")
					}
				}
				if flavor == sb.MySQL && strings.Count(db.stmt, "?") != len(db.args) || flavor == sb.PostgreSQL && !strings.Contains(db.stmt, "$1") {
					t.Fatal("占位符与方言不一致")
				}
			}
			if _, err := q.Grants(ctx, actor, ids); err != nil {
				t.Fatal(err)
			}
			check(1, "WITH RECURSIVE", " UNION ", "removed_at IS NULL", "deleted_at IS NULL", "r.all_users", "r.resource_id IN", "GROUP BY r.resource_id")
			db.rows = &listRows{ids: []string{ids[1]}}
			found, err := q.ExpertBindings(ctx, expert, ids)
			if err != nil || !found[ids[1]] || found[ids[0]] {
				t.Fatal("专家绑定映射错误")
			}
			check(2, "expert_knowledge_bases", "expert_id =", "kb_id IN")
			db.rows = &listRows{}
			large := make([]string, 513)
			for i := range large {
				large[i] = "a"
			}
			large[512] = "last"
			if _, err := q.Grants(ctx, actor, large); err != nil || db.calls != 4 || db.rows.closed != 2 || db.args[len(db.args)-1] != "last" || strings.Count(db.stmt, "r.resource_id IN") != 1 {
				t.Fatal("分批绑定必须独立且逐批关闭结果集")
			}
			failure := errors.New("读取失败")
			db.rows = &listRows{ids: []string{"a"}, iterErr: failure}
			if grants, err := q.Grants(ctx, actor, ids); err != failure || grants != nil || db.rows.closed != 1 {
				t.Fatal("不应返回部分授权或丢失原始错误")
			}
			db.rows = &listRows{ids: []string{"a"}, scanErr: failure}
			if found, err := q.ExpertBindings(ctx, expert, ids); err != failure || found != nil || db.rows.closed != 1 {
				t.Fatal("不应返回部分绑定或丢失原始错误")
			}
			db.err = failure
			if _, err := q.ActorActive(ctx, actor); err != failure || strings.Contains(db.stmt, actor) {
				t.Fatal("账号查询应使用绑定参数并保留错误")
			}
			if _, err := q.ContentAccess(ctx, actor, "a"); err != failure {
				t.Fatal("单项授权错误未原样返回")
			}
		})
	}
}
