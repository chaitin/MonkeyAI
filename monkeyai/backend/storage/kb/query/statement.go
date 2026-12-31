package query

import (
	"context"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	sb "github.com/huandu/go-sqlbuilder"
)

// 仅接受包内固定语句，参数由 Builder 按驱动方言展开。
func (q reads) row(ctx context.Context, stmt string, args ...any) storage.Row {
	sql, params := sb.Build(stmt, args...).BuildWithFlavor(q.flavor)
	return q.db.QueryRow(ctx, sql, params...)
}
func (q *Queries) change(ctx context.Context, stmt string, args ...any) (int64, error) {
	sql, params := sb.Build(stmt, args...).BuildWithFlavor(q.flavor)
	return q.exec.Exec(ctx, sql, params...)
}
func (q *Queries) apply(ctx context.Context, stmt string, args ...any) error {
	_, err := q.change(ctx, stmt, args...)
	return err
}
func collect[T any](ctx context.Context, q reads, scan func(storage.Row, *T) error, stmt string, args ...any) ([]T, error) {
	sql, params := sb.Build(stmt, args...).BuildWithFlavor(q.flavor)
	rows, err := q.db.Query(ctx, sql, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
func scalar[T any](row storage.Row, v *T) error { return row.Scan(v) }
func one[T any](row storage.Row) (T, error)     { var v T; err := row.Scan(&v); return v, err }
