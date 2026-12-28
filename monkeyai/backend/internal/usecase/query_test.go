package usecase

import (
	"context"
	"errors"
	"testing"
)

func TestQuery(t *testing.T) {
	denied := errors.New("无权限")
	projected := 0
	q := Query(func(ctx context.Context, id string) (string, error) {
		if id == "" {
			return "不可返回", denied
		}
		return id, nil
	}, func(value string) string { projected++; return "文档:" + value })
	if out, err := q(t.Context(), ""); err != denied || out != "" || projected != 0 {
		t.Fatalf("拒绝后不应投影：%q %v", out, err)
	}
	if out, err := q(t.Context(), "1"); err != nil || out != "文档:1" || projected != 1 {
		t.Fatalf("未投影查询结果：%q %v", out, err)
	}
}

func TestQueryRequiresCallbacks(t *testing.T) {
	for name, build := range map[string]func(){
		"缺少授权读取": func() { Query[string, string, string](nil, func(v string) string { return v }) },
		"缺少投影": func() {
			Query[string, string, string](func(context.Context, string) (string, error) { return "", nil }, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("缺少策略或投影时应拒绝装配")
				}
			}()
			build()
		})
	}
}
