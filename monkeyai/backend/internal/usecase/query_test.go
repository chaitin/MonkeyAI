package usecase

import (
	"context"
	"errors"
	"testing"
)

func TestQuery(t *testing.T) {
	var zero Handler[string, string]
	if _, err := zero.Execute(t.Context(), "doc"); err == nil {
		t.Fatal("未注册的用例不应执行")
	}
	denied := errors.New("无权限")
	projected := 0
	q := Query(func(ctx context.Context, id string) (string, error) {
		if id == "" {
			return "不可返回", denied
		}
		return id, nil
	}, func(value string) string { projected++; return "文档:" + value })
	if out, err := q.Execute(t.Context(), ""); err != denied || out != "" || projected != 0 {
		t.Fatalf("拒绝后不应投影：%q %v", out, err)
	}
	if out, err := q.Execute(t.Context(), "1"); err != nil || out != "文档:1" || projected != 1 {
		t.Fatalf("未投影查询结果：%q %v", out, err)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("缺少策略时应拒绝装配")
		}
	}()
	Query[string, string, string](nil, func(s string) string { return s })
}
