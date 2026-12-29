package usecase

import (
	"context"
	"errors"
	"testing"
)

func TestCommand(t *testing.T) {
	for _, fail := range []string{"授权", "写入", "审计", "提交", ""} {
		t.Run(fail, func(t *testing.T) {
			cause := errors.New("原始错误")
			var steps string
			step := func(name string) error {
				steps += name
				if name == fail {
					return cause
				}
				return nil
			}
			cmd := Command(func(ctx context.Context, fn func(int) error) error {
				if err := fn(1); err != nil {
					return err
				}
				return step("提交")
			}, func(ctx context.Context, tx int, in int) (int, error) { return tx + in, step("授权") },
				func(ctx context.Context, w int, in int) error {
					if w != 3 || in != 2 {
						t.Fatal("写入目标错误")
					}
					return step("写入")
				},
				func(ctx context.Context, tx, w int) (int, error) { return tx + w, step("审计") })
			out, err := cmd(t.Context(), 2)
			if fail == "" {
				if out != 4 || err != nil || steps != "授权写入审计提交" {
					t.Fatal("成功顺序或返回值错误")
				}
				return
			}
			want := map[string]string{"授权": "授权", "写入": "授权写入", "审计": "授权写入审计", "提交": "授权写入审计提交"}
			if err != cause || out != 0 || steps != want[fail] {
				t.Fatalf("失败时结果或执行顺序不符：%d %v %s", out, err, steps)
			}
		})
	}
}
