package kb

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/kb/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/jackc/pgx/v5"
)

const quotaCode = "KB_STORAGE_QUOTA_EXCEEDED"
const storageField = "per_user_storage_limit_bytes"

func parseLimit(raw json.RawMessage) (int64, error) {
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, resource.Invalid("容量必须为整数字节数").WithCause(err)
	}
	if string(raw) == "null" || n < 0 || n > 1_000_000_000_000 || n%1_000_000 != 0 {
		return 0, resource.Invalid("容量须为 0 或 1 MB 至 1 TB 的整 MB")
	}
	return n, nil
}

func storageLimit(ctx context.Context, q resource.Queryer) (int64, error) {
	raw, err := sqlc.New(q).KbStorageLimit(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return parseLimit(raw)
}

func ownerUsage(ctx context.Context, q resource.Queryer, owner string) (int64, error) {
	return sqlc.New(q).KbOwnerUsage(ctx, owner)
}

func (s *Service) storageInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := identity.UserFromContext(ctx)
	if !ok {
		resource.Fail(ctx, w, resource.NotFound)
		return
	}
	limit, err := storageLimit(ctx, s.store.Pool)
	if err != nil {
		resource.Fail(ctx, w, err)
		return
	}
	used, err := ownerUsage(ctx, s.store.Pool, user.ID)
	if err != nil {
		resource.Fail(ctx, w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	resource.JSON(ctx, w, 200, resource.Object{"storage_usage": resource.Object{"used_bytes": used, storageField: limit, "available_bytes": max(0, limit-used), "backfill_complete": s.backfill.Load() == quotaReady}})
}

// Take configuration and owner locks before the KB and document row locks.
func lockQuota(ctx context.Context, tx pgx.Tx, kb string) (string, error) {
	owner, err := sqlc.New(tx).KbStorageOwner(ctx, kb)
	if err != nil || owner == "" {
		return owner, err
	}
	if err = sqlc.New(tx).KbReadLockSettings(ctx); err != nil {
		return "", err
	}
	err = sqlc.New(tx).KbLockOwner(ctx, owner)
	return owner, err
}

func (s *Service) checkQuota(ctx context.Context, tx pgx.Tx, kb, actor string, locked *string, delta int64) error {
	if delta <= 0 {
		return nil
	}
	owner, err := sqlc.New(tx).KbStorageOwner(ctx, kb)
	if err != nil {
		return err
	}
	if locked != nil && *locked != owner {
		return resource.Conflict
	}
	if owner == "" {
		return nil
	}
	limit, err := storageLimit(ctx, tx)
	if err != nil || limit == 0 {
		return err
	}
	if s.backfill.Load() != quotaReady {
		if s.storage == nil {
			return web.Reject(503, "kb_storage_unavailable", "容量统计暂不可用")
		}
		// Another instance may have finished while this worker was waiting for its turn.
		_, cursor, e := s.progress(ctx, sqlc.New(tx))
		if e != nil {
			return web.Reject(503, "kb_storage_unavailable", "容量统计暂不可用").WithCause(e)
		}
		if cursor != "done" {
			return nil
		}
		s.backfill.Store(quotaReady)
	}
	used, err := ownerUsage(ctx, tx, owner)
	if err != nil {
		return err
	}
	available := max(0, limit-used)
	if delta <= available {
		return nil
	}
	e := web.Reject(409, quotaCode, "知识库容量不足，请释放空间后重试")
	if owner == actor {
		e.References = resource.Object{"available_bytes": available, "required_bytes": delta}
	}
	return e
}

func imageKeys(kb, content, kind string) (map[string]bool, error) {
	keys := map[string]bool{}
	prefix := assetURL(kb, "")
	if !strings.Contains(content, "/api/kb/") {
		return keys, nil
	}
	visit := func(src string) bool {
		u, err := url.Parse(src)
		if err == nil && strings.HasPrefix(u.Path, prefix) {
			name := strings.TrimPrefix(u.Path, prefix)
			if assetName.MatchString(name) {
				keys[assetObjectKey(kb, name)] = true
			}
		}
		return false
	}
	scan := replaceAllMarkdownImages
	if kind == "html" || kind == "htm" {
		scan = replaceHTMLImagesMatching
	}
	_, err := scan(content, visit, nil)
	return keys, err
}

func (s *Service) objectSize(ctx context.Context, key string) (int64, error) {
	if key == "" {
		return 0, nil
	}
	if store, ok := s.storage.(interface {
		HeadImmutable(context.Context, string) (int64, string, error)
	}); ok {
		n, _, err := store.HeadImmutable(ctx, key)
		return n, err
	}
	if store, ok := s.storage.(ImportStorage); ok {
		_, _, n, err := store.OriginalInfo(ctx, key)
		return n, err
	}
	return 0, errors.New("知识库对象存储不支持读取大小")
}

func (s *Service) imageBytes(ctx context.Context, kb, content, kind string) (int64, error) {
	keys, err := imageKeys(kb, content, kind)
	if err != nil {
		return 0, err
	}
	var total int64
	for key := range keys {
		n, err := s.objectSize(ctx, key)
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

func quotaFailure(e *resource.Error) resource.Object {
	return resource.Object{"status": "failed", "code": e.Code, "error": e.Message, "references": e.References, "retryable": false}
}

func addTotalSize(out, item resource.Object) {
	if size, ok := item["total_size_bytes"]; ok && size != nil && item.String("node_type") == "document" {
		out["total_size_bytes"] = objectInt64(size)
	}
}
