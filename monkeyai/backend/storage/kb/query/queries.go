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
}

type Queries struct {
	db     Executor
	flavor sb.Flavor
}

func New(db Executor, flavor sb.Flavor) *Queries {
	return &Queries{db: db, flavor: flavor}
}
