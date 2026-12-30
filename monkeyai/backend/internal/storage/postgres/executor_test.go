package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type rowSource struct{ err error }

func (s rowSource) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, s.err }

func (s rowSource) QueryRow(context.Context, string, ...any) pgx.Row { return s }
func (s rowSource) Scan(...any) error                                { return s.err }

type transaction struct {
	pgx.Tx
	err error
}

func (tx transaction) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.NewCommandTag("UPDATE 2"), tx.err
}

func TestExecutionCapabilities(t *testing.T) {
	ctx := t.Context()
	read := postgres.NewQueryer(rowSource{pgx.ErrNoRows})
	if _, writable := read.(storage.Executor); writable {
		t.Fatal("只读适配不得提供 Exec")
	}
	if err := read.QueryRow(ctx, "SELECT 1").Scan(); err != pgx.ErrNoRows {
		t.Fatal("只读适配应保留原始扫描错误")
	}
	if rows, err := read.Query(ctx, "SELECT 1"); rows != nil || err != pgx.ErrNoRows {
		t.Fatal("只读适配应保留多行查询原始错误")
	}
	write := postgres.NewExecutor(transaction{})
	if n, err := write.Exec(ctx, "UPDATE t SET n=1"); err != nil || n != 2 {
		t.Fatalf("影响行数不符：%d %v", n, err)
	}
	failure := errors.New("执行失败")
	if _, err := postgres.NewExecutor(transaction{err: failure}).Exec(ctx, "UPDATE t SET n=1"); err != failure {
		t.Fatal("写入适配应保留原始执行错误")
	}
}
