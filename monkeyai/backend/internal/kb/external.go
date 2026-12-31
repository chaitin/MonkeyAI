package kb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

func (s *Service) ConfigureIndex(ctx context.Context, c *kbstore.ExternalConfig) error {
	if err := pgkb.NewStore(s.store.Pool).Configure(ctx, c); err != nil {
		return err
	}
	if c != nil && !c.ReadDisabled {
		scopes, err := pgkb.External(s.store.Pool).ActiveScopes(ctx, c.Namespace)
		if err != nil {
			return err
		}
		for _, scope := range scopes {
			if err = c.Index.Prepare(ctx, scope); err != nil {
				return err
			}
		}
	}
	s.external = c
	return nil
}
func (s *Service) runIndexCleanup(ctx context.Context) {
	s.external.RunCleanup(ctx, pgkb.NewStore(s.store.Pool).Collect, func(error) { slog.WarnContext(ctx, "知识库向量清理失败，将在下轮重试") })
}
func (s *Service) publishDocument(ctx context.Context, tx pgx.Tx, job kbstore.Job, id string, revision int32) error {
	model, dim := learningJobTarget(job)
	q := pgkb.Index(tx, true)
	scope, err := q.EnsureScope(ctx, s.external.Namespace, job.KbID, model, dim)
	if err != nil {
		return err
	}
	attempt := kbstore.Attempt{ID: job.ID, WorkerID: optionalString(s.workerID()), Attempts: job.Attempts}
	if err = q.StagePoints(ctx, scope, id, revision, attempt); err != nil {
		return err
	}
	if err = q.CheckBatch(ctx, scope, id, revision, attempt); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	batch := kbstore.Batch{Scope: scope, Document: id, Revision: revision, Attempt: attempt}
	err = batch.Publish(ctx, pgkb.NewStore(s.store.Pool).Progress, s.external.Index, func(ctx context.Context, model, content string) ([]float64, error) {
		if s.models == nil {
			return nil, embeddingNotConfigured()
		}
		result, err := s.models.EmbedText(ctx, model, content)
		return result.Vector, err
	})
	if errors.Is(err, kbstore.ErrStale) || errors.Is(err, pgx.ErrNoRows) {
		return errLearningJobCanceled
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errVectorLearningFailed, err)
	}
	return nil
}
