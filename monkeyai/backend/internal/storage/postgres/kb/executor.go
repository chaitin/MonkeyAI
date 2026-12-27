package kb

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb/query"
	sb "github.com/huandu/go-sqlbuilder"
	"github.com/jackc/pgx/v5"
)

type executor struct{ tx pgx.Tx }

func New(tx pgx.Tx) *query.Queries {
	return query.New(executor{tx: tx}, sb.PostgreSQL)
}

func (e executor) QueryRow(ctx context.Context, stmt string, args ...any) query.Row {
	return e.tx.QueryRow(ctx, stmt, args...)
}
