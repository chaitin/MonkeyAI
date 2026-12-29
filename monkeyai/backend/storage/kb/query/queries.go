package query

import (
	"context"

	sb "github.com/huandu/go-sqlbuilder"
)

type Row interface {
	Scan(...any) error
}

type Executor interface {
	QueryRow(context.Context, string, ...any) Row
	Exec(context.Context, string, ...any) (int64, error)
}

type Reads struct {
	db     Executor
	flavor sb.Flavor
}

type Queries struct{ Reads }

func New(db Executor, flavor sb.Flavor) *Queries {
	return &Queries{Reads{db: db, flavor: flavor}}
}
