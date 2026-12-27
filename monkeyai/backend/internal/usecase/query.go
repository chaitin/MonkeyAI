package usecase

import (
	"context"
	"errors"
)

type Handler[I, O any] struct {
	run func(context.Context, I) (O, error)
}

func (h Handler[I, O]) Execute(ctx context.Context, in I) (O, error) {
	if h.run == nil {
		var zero O
		return zero, errors.New("用例未注册")
	}
	return h.run(ctx, in)
}

func Query[I, S, O any](read func(context.Context, I) (S, error), project func(S) O) Handler[I, O] {
	if read == nil || project == nil {
		panic("查询缺少授权读取或结果投影")
	}
	return Handler[I, O]{run: func(ctx context.Context, in I) (O, error) {
		value, err := read(ctx, in)
		if err != nil {
			var zero O
			return zero, err
		}
		return project(value), nil
	}}
}
