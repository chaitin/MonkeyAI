package kb

import (
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/database"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb/query"
	sb "github.com/huandu/go-sqlbuilder"
	"github.com/jackc/pgx/v5"
)

func Read(db database.Queryer) View {
	return view{db: db, Reads: query.NewReads(postgres.NewQueryer(db), sb.PostgreSQL)}
}

func New(tx pgx.Tx) *query.Queries {
	return query.New(postgres.NewExecutor(tx), sb.PostgreSQL)
}
