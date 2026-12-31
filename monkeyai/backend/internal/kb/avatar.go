package kb

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/go-chi/chi/v5"
)

func (s *Service) serveAvatar(w http.ResponseWriter, req *http.Request, admin bool) {
	ctx := req.Context()
	id := chi.URLParam(req, "id")
	var key string
	err := catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
		kb, err := v.Resource(ctx, id)
		if err != nil {
			return err
		}
		key = kb.AvatarKey
		if admin {
			return nil
		}
		user, ok := identity.UserFromContext(ctx)
		if !ok {
			return resource.NotFound
		}
		permission, err := contentPermissions(ctx, v, kb.KnowledgeBase, user.ID)
		if err != nil {
			return err
		}
		if !permission.CanRead {
			return resource.NotFound
		}
		return nil
	})
	if err != nil {
		resource.Fail(ctx, w, err)
		return
	}
	if key == "" {
		resource.Fail(req.Context(), w, resource.NotFound)
		return
	}
	data, mime, err := s.readAvatarObject(ctx, key)
	if err != nil {
		resource.Fail(req.Context(), w, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if _, err := w.Write(data); err != nil {
		slog.With("error", err, "module", "kb").ErrorContext(req.Context(), "写入输出失败")
	}
}

func (s *Service) readAvatarObject(ctx context.Context, key string) ([]byte, string, error) {
	body, err := s.storage.Get(ctx, key)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if err := body.Close(); err != nil {
			slog.With("error", err, "module", "kb").ErrorContext(ctx, "关闭资源失败")
		}
	}()
	data, err := io.ReadAll(io.LimitReader(body, 2<<20))
	if err != nil {
		slog.With("error", err, "module", "kb").WarnContext(ctx, "读取知识库头像失败")
		return nil, "", resource.Error{Status: http.StatusBadGateway, Code: "storage_corrupted", Message: "知识库图标读取失败"}.WithCause(err)
	}
	if len(data) >= 2<<20 || assetMIME(data) == "" {
		return nil, "", resource.Error{Status: http.StatusBadGateway, Code: "storage_corrupted", Message: "知识库图标读取失败"}.WithCause(errors.New("知识库图标大小或媒体类型无效"))
	}
	return data, assetMIME(data), nil
}
