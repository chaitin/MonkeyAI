package postgres

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	"github.com/jackc/pgx/v5"
)

type rowSource interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type queryer struct{ db rowSource }

func NewQueryer(db rowSource) storage.Queryer {
	return queryer{db}
}

func (q queryer) QueryRow(ctx context.Context, stmt string, args ...any) storage.Row {
	return q.db.QueryRow(ctx, stmt, args...)
}

func (q queryer) Query(ctx context.Context, stmt string, args ...any) (storage.Rows, error) {
	return q.db.Query(ctx, stmt, args...)
}

type executor struct {
	queryer
	tx pgx.Tx
}

func NewExecutor(tx pgx.Tx) storage.Executor {
	return executor{queryer{tx}, tx}
}

func (e executor) Exec(ctx context.Context, stmt string, args ...any) (int64, error) {
	tag, err := e.tx.Exec(ctx, stmt, args...)
	return tag.RowsAffected(), err
}
