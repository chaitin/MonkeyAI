package usecase

import "context"

// Command 仅在必要审计和事务提交均成功后发布结果。
func Command[I, T, S, O any](
	within func(context.Context, func(T) error) error,
	authorize func(context.Context, T, I) (S, error),
	write func(context.Context, S, I) error,
	finish func(context.Context, T, S) (O, error),
) Handler[I, O] {
	if within == nil || authorize == nil || write == nil || finish == nil {
		panic("写用例缺少必需回调")
	}
	return func(ctx context.Context, in I) (O, error) {
		var out O
		err := within(ctx, func(tx T) error {
			scoped, err := authorize(ctx, tx, in)
			if err != nil {
				return err
			}
			if err = write(ctx, scoped, in); err != nil {
				return err
			}
			out, err = finish(ctx, tx, scoped)
			return err
		})
		if err != nil {
			var zero O
			return zero, err
		}
		return out, nil
	}
}
