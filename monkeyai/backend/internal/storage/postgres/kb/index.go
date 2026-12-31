package kb

import (
	"context"
	"errors"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/database"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb/query"
	sb "github.com/huandu/go-sqlbuilder"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Index(tx pgx.Tx, external bool) *query.Queries {
	if external {
		return query.NewExternal(postgres.NewExecutor(tx), sb.PostgreSQL)
	}
	return New(tx)
}
func Live(db database.Queryer) query.Reads {
	return query.NewReads(postgres.NewQueryer(db), sb.PostgreSQL)
}
func External(db database.Queryer) query.Reads {
	return query.ExternalReads(postgres.NewQueryer(db), sb.PostgreSQL)
}

func (s *Store) Progress(ctx context.Context, fn func(kbstore.Progress) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(Index(tx, true)) })
}
func (s *Store) Collect(ctx context.Context, fn func(kbstore.Collector) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(Index(tx, true)) })
}
func (s *Store) Configure(ctx context.Context, c *kbstore.ExternalConfig) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var external, local bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass('kb_external_installation') IS NOT NULL,EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid='knowledge_base_chunks'::regclass AND attname='embedding' AND NOT attisdropped)`).Scan(&external, &local); err != nil {
			return err
		}
		if external == local || external != (c != nil) {
			return errors.New("知识库安装结构与所选向量存储不一致，禁止原地切换")
		}
		if c == nil {
			return nil
		}
		if c.Index == nil {
			return errors.New("缺少外置向量实现")
		}
		if _, err := tx.Exec(ctx, "LOCK TABLE kb_external_installation IN EXCLUSIVE MODE"); err != nil {
			return err
		}
		return Index(tx, true).PreparePoints(ctx, c.Namespace)
	})
}

type Jobs interface {
	RenewKbLearningJob(context.Context, kbstore.Attempt) (int64, error)
	ReleaseCanceledKnowledgeJob(context.Context, kbstore.Attempt) error
	FailKbLearningJob(context.Context, kbstore.Failure) error
	FinishKbLearningJob(context.Context, kbstore.Attempt) error
	SaveKnowledgeConcurrency(context.Context, kbstore.Concurrency) error
}

func Worker(pool *pgxpool.Pool) Jobs { return &worker{pool} }

type worker struct{ pool *pgxpool.Pool }

func (w *worker) write(ctx context.Context, fn func(*query.Queries) error) error {
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error { return fn(New(tx)) })
}
func (w *worker) RenewKbLearningJob(ctx context.Context, a kbstore.Attempt) (int64, error) {
	var n int64
	err := w.write(ctx, func(q *query.Queries) error { var err error; n, err = q.RenewKbLearningJob(ctx, a); return err })
	return n, err
}
func (w *worker) ReleaseCanceledKnowledgeJob(ctx context.Context, a kbstore.Attempt) error {
	return w.write(ctx, func(q *query.Queries) error { return q.ReleaseCanceledKnowledgeJob(ctx, a) })
}
func (w *worker) FailKbLearningJob(ctx context.Context, a kbstore.Failure) error {
	return w.write(ctx, func(q *query.Queries) error { return q.FailKbLearningJob(ctx, a) })
}
func (w *worker) FinishKbLearningJob(ctx context.Context, a kbstore.Attempt) error {
	return w.write(ctx, func(q *query.Queries) error { return q.FinishKbLearningJob(ctx, a) })
}
func (w *worker) SaveKnowledgeConcurrency(ctx context.Context, a kbstore.Concurrency) error {
	return w.write(ctx, func(q *query.Queries) error { return q.SaveKnowledgeConcurrency(ctx, a) })
}
