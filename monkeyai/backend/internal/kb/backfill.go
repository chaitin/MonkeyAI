package kb

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/aws/smithy-go"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/kb/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	quotaUnknown int32 = iota
	quotaRunning
	quotaReady
)

func (s *Service) runBackfill(ctx context.Context) {
	if s.storage == nil {
		return
	}
	for ctx.Err() == nil {
		done, err := s.backfillBatch(ctx)
		if done {
			return
		}
		wait := 200 * time.Millisecond
		if err != nil && ctx.Err() == nil {
			slog.With("error", err).WarnContext(ctx, "知识库容量回填失败，稍后重试")
			wait = 15 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// A missing marker starts a fresh pass. Never treat a failed GET as an empty database.
func (s *Service) readProgress(ctx context.Context, key string) (string, error) {
	reader, err := s.storage.Get(ctx, key)
	if err != nil {
		var api smithy.APIError
		if errors.As(err, &api) && api.ErrorCode() == "NoSuchKey" {
			return "", nil
		}
		return "", err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, 37))
	if err != nil {
		return "", err
	}
	cursor := string(data)
	if cursor != "done" {
		if err = uuid.Validate(cursor); err != nil {
			return "", err
		}
	}
	return cursor, nil
}

func (s *Service) progress(ctx context.Context, q *sqlc.Queries) (string, string, error) {
	namespace, err := q.KbBackfillNamespace(ctx)
	if err != nil {
		return "", "", err
	}
	key := "internal/maintenance/kb/80/" + resource.Hash(namespace)
	cursor, err := s.readProgress(ctx, key)
	return key, cursor, err
}

// Only historical objects may be missing. Live writes still require accurate sizes.
func (s *Service) backfillObjectSize(ctx context.Context, id, key string) int64 {
	size, err := s.objectSize(ctx, key)
	if err != nil {
		if ctx.Err() == nil {
			slog.With("document_id", id, "object_key", key, "error", err.Error()).WarnContext(ctx, "历史文档对象大小读取失败，该对象按 0 字节计入")
		}
		return 0
	}
	return size
}

func (s *Service) backfillBatch(ctx context.Context) (bool, error) {
	conn, err := s.store.Pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	q := sqlc.New(conn)
	lock, err := q.KbBackfillLock(ctx)
	if err != nil {
		return false, err
	}
	if !lock {
		return false, nil
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if e := q.KbBackfillUnlock(cleanup); e != nil {
			conn.Conn().Close(cleanup)
			slog.With("error", e).WarnContext(cleanup, "释放容量回填锁失败")
		}
	}()
	marker, cursor, err := s.progress(ctx, q)
	if err != nil {
		s.backfill.Store(quotaUnknown)
		return false, err
	}
	if cursor == "done" {
		s.backfill.Store(quotaReady)
		return true, nil
	}
	s.backfill.Store(quotaRunning)
	ids, err := q.KbBackfillIDs(ctx, cursor)
	if err != nil {
		return false, err
	}
	var batch []sqlc.KbBackfillSaveParams
	for _, id := range ids {
		d, err := q.KbBackfillSource(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return false, err
		}
		row := sqlc.KbBackfillSaveParams{ID: id, Revision: d.Revision, SizeBytes: d.BodyBytes}
		row.FileSizeBytes = s.backfillObjectSize(ctx, id, d.OriginalKey)
		keys, err := imageKeys(d.KbID, d.Content, d.Kind)
		if err != nil {
			slog.With("document_id", id, "error", err.Error()).WarnContext(ctx, "历史文档图片引用解析失败，图片大小按 0 字节计入")
		} else {
			for key := range keys {
				if err := ctx.Err(); err != nil {
					return false, err
				}
				row.ImageSizeBytes += s.backfillObjectSize(ctx, id, key)
			}
		}
		batch = append(batch, row)
	}
	next := "done"
	if len(ids) > 0 {
		next = ids[len(ids)-1]
		err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			for _, row := range batch {
				n, e := sqlc.New(tx).KbBackfillSave(ctx, row)
				if e != nil {
					return e
				}
				if n == 0 {
					next = cursor
					break
				}
			}
			return nil
		})
		if err != nil || next == cursor {
			return false, err
		}
	}
	if next != "done" {
		return false, s.storage.Put(ctx, marker, []byte(next), "text/plain")
	}
	// Publish completion between writes. All new writes after this lock see the same marker.
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := sqlc.New(tx).KbLockSettings(ctx); err != nil {
			return err
		}
		return s.storage.Put(ctx, marker, []byte("done"), "text/plain")
	})
	if err != nil {
		return false, err
	}
	s.backfill.Store(quotaReady)
	return true, nil
}
