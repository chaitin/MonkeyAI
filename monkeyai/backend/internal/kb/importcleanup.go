package kb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/kb/sqlc"
)

// CleanupImports removes only expired original objects no document references.
// Tokens last 24h; the 48h cutoff leaves an extra day for in-flight requests.
func (s *Service) CleanupImports(ctx context.Context) error {
	return s.cleanupImports(ctx, new(string))
}

func (s *Service) cleanupImports(ctx context.Context, after *string) error {
	storage, ok := s.storage.(interface {
		WalkOriginals(context.Context, time.Time, *string, func(string) error) error
	})
	if !ok {
		return nil
	}
	return storage.WalkOriginals(ctx, time.Now().Add(-48*time.Hour), after, func(key string) error {
		parts := strings.Split(key, "/")
		if len(parts) != 5 || parts[0] != "knowledge" || parts[2] != "imports" || !strings.HasPrefix(parts[4], "original.") {
			return nil
		}
		return s.removeExpiredOriginal(ctx, parts[1], key)
	})
}

func (s *Service) runImportCleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	var after, imagesAfter string
	for {
		run, cancel := context.WithTimeout(ctx, 10*time.Minute)
		err := errors.Join(s.cleanupImports(run, &after), s.cleanupImages(run, &imagesAfter))
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.With("error", err).WarnContext(ctx, "知识库过期上传清理失败")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

const imageMarkerPrefix = "internal/maintenance/kb/pending-images/"

type cleanupStorage interface {
	ModifiedAt(context.Context, string) (time.Time, error)
	WalkExpired(context.Context, string, time.Time, *string, func(string) error) error
}

// A fresh upload renews its grace period. Do not mark an existing permanent asset.
func (s *Service) markImageUpload(ctx context.Context, id, name string) error {
	store, ok := s.storage.(cleanupStorage)
	if !ok {
		return nil
	}
	marker := imageMarkerPrefix + id + "/" + name
	when, err := store.ModifiedAt(ctx, assetObjectKey(id, name))
	if err != nil {
		return err
	}
	if !when.IsZero() {
		pending, err := store.ModifiedAt(ctx, marker)
		if err != nil || pending.IsZero() {
			return err
		}
	}
	return s.storage.Put(ctx, marker, []byte("pending"), "text/plain")
}

func (s *Service) cleanupImages(ctx context.Context, after *string) error {
	store, ok := s.storage.(cleanupStorage)
	if !ok {
		return nil
	}
	// Group adjacent markers so a document is parsed once per batch, not once per image.
	before := time.Now().Add(-48 * time.Hour)
	var kb, lastMarker string
	pending := make(map[string]string)
	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		if err := s.removeExpiredImages(ctx, store, kb, pending, before); err != nil {
			return err
		}
		// Resume after the last completed batch if the scan times out.
		*after = lastMarker
		clear(pending)
		return nil
	}
	cursor := *after
	err := store.WalkExpired(ctx, imageMarkerPrefix, before, &cursor, func(marker string) error {
		id, name, ok := strings.Cut(strings.TrimPrefix(marker, imageMarkerPrefix), "/")
		if !ok || uuid.Validate(id) != nil || !assetName.MatchString(name) {
			return nil
		}
		if id != kb || len(pending) >= 32 {
			if err := flush(); err != nil {
				return err
			}
		}
		kb, lastMarker = id, marker
		pending[assetObjectKey(id, name)] = marker
		return nil
	})
	if err != nil {
		return err
	}
	if err = flush(); err != nil {
		return err
	}
	*after = cursor
	return nil
}

// The same KB lock protects uploads, document saves and the final deletion decision.
func (s *Service) removeExpiredImages(ctx context.Context, store cleanupStorage, kb string, pending map[string]string, before time.Time) error {
	return pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		_, err := q.LockKbResource(ctx, kb)
		deleted := errors.Is(err, pgx.ErrNoRows)
		if err != nil && !deleted {
			return err
		}
		for key, marker := range pending {
			modified, err := store.ModifiedAt(ctx, marker)
			if err != nil {
				return err
			}
			if modified.IsZero() || !modified.Before(before) {
				delete(pending, key)
			}
		}
		used := make(map[string]bool)
		if !deleted {
			page := sqlc.KbImageDocumentsParams{KbID: kb}
			for len(used) < len(pending) {
				docs, err := q.KbImageDocuments(ctx, page)
				if err != nil {
					return err
				}
				if len(docs) == 0 {
					break
				}
				for _, doc := range docs {
					keys, err := imageKeys(kb, doc.Content, doc.Kind)
					if err != nil {
						return fmt.Errorf("document %s: %w", doc.ID, err)
					}
					for key := range keys {
						if _, ok := pending[key]; ok {
							used[key] = true
						}
					}
					page.AfterID = doc.ID
				}
			}
		}
		for key, marker := range pending {
			if !used[key] {
				if err := s.storage.Delete(ctx, key); err != nil {
					return err
				}
			}
			if err := s.storage.Delete(ctx, marker); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) removeExpiredOriginal(ctx context.Context, id, key string) error {
	if uuid.Validate(id) != nil {
		return nil
	}
	return pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		if _, err := q.LockKbResource(ctx, id); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if store, ok := s.storage.(cleanupStorage); ok {
			modified, err := store.ModifiedAt(ctx, key)
			if err != nil || modified.IsZero() || !modified.Before(time.Now().Add(-48*time.Hour)) {
				return err
			}
		}
		used, err := q.KbOriginalReferenced(ctx, key)
		if err != nil || used {
			return err
		}
		return s.storage.Delete(ctx, key)
	})
}
