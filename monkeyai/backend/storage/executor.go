package storage

import "context"

type Row interface {
	Scan(...any) error
}

type Rows interface {
	Row
	Next() bool
	Err() error
	Close()
}

type Queryer interface {
	QueryRow(context.Context, string, ...any) Row
	Query(context.Context, string, ...any) (Rows, error)
}

type Executor interface {
	Queryer
	Exec(context.Context, string, ...any) (int64, error)
}
