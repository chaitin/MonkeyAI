package kb

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb/query"
	sb "github.com/huandu/go-sqlbuilder"
	"github.com/jackc/pgx/v5"
)

type executor struct{ db resource.Queryer }

func Read(db resource.Queryer) DocumentView {
	return DocumentView{access{db}, query.New(executor{db}, sb.PostgreSQL).Reads}
}

func New(tx pgx.Tx) *query.Queries {
	return query.New(executor{tx}, sb.PostgreSQL)
}

func (e executor) QueryRow(ctx context.Context, stmt string, args ...any) query.Row {
	return e.db.QueryRow(ctx, stmt, args...)
}

func (e executor) Exec(ctx context.Context, stmt string, args ...any) (int64, error) {
	tag, err := e.db.Exec(ctx, stmt, args...)
	return tag.RowsAffected(), err
}
