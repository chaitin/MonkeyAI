package usecase

import "context"

type Handler[I, O any] func(context.Context, I) (O, error)

func Query[I, S, O any](read func(context.Context, I) (S, error), project func(S) O) Handler[I, O] {
	if read == nil || project == nil {
		panic("查询缺少授权读取或结果投影")
	}
	return func(ctx context.Context, in I) (O, error) {
		value, err := read(ctx, in)
		if err != nil {
			var zero O
			return zero, err
		}
		return project(value), nil
	}
}
