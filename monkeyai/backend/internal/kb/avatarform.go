package kb

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	_ "golang.org/x/image/webp"
)

const avatarUploadLimit = 1 << 20
const avatarChangeKey = "avatar"

// 仅保存处理器可构造此类型，JSON 中的对象不能指定存储键。
type avatarChange struct {
	data []byte
	mime string
	key  string
	old  string
}

func packAvatarDraft(in, d resource.Object) {
	delete(d, avatarChangeKey)
	if a, ok := in[avatarChangeKey].(*avatarChange); ok {
		d["_avatar_key"] = a.key
	}
}
func unpackAvatarDraft(_ context.Context, d resource.Object) error {
	if key, ok := d["_avatar_key"].(string); ok {
		d[avatarChangeKey] = &avatarChange{key: key}
	}
	return nil
}

func readAvatar(data []byte) (*avatarChange, error) {
	if len(data) > avatarUploadLimit {
		return nil, resource.InvalidCode("kb_avatar_too_large", "图标大小不能超过 1 MiB")
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	contentType := map[string]string{"png": "image/png", "jpeg": "image/jpeg", "webp": "image/webp"}[format]
	if err != nil || contentType == "" {
		return nil, resource.InvalidCode("kb_avatar_invalid", "请选择有效的 PNG、JPG/JPEG 或 WebP 图片").WithCause(err)
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return nil, resource.InvalidCode("kb_avatar_invalid", "图标图片损坏").WithCause(err)
	}
	return &avatarChange{data: data, mime: contentType}, nil
}

func parseKbForm(w http.ResponseWriter, r *http.Request) (resource.Object, *avatarChange, error) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var in resource.Object
	if mediaType != "multipart/form-data" {
		err := resource.Decode(w, r, &in)
		return in, nil, err
	}
	// Keep the existing 1 MiB metadata allowance, plus one 1 MiB image and framing.
	r.Body = http.MaxBytesReader(w, r.Body, 2*avatarUploadLimit+16384)
	if err := r.ParseMultipartForm(2 * avatarUploadLimit); err != nil {
		return nil, nil, resource.InvalidCode("kb_form_invalid", "知识库表单无效或图标大小超过 1 MiB").WithCause(err)
	}
	defer r.MultipartForm.RemoveAll()
	metadata := r.MultipartForm.Value["metadata"]
	if len(metadata) != 1 || len(metadata[0]) > 1<<20 {
		return nil, nil, resource.InvalidCode("kb_form_invalid", "知识库 metadata 必须为 JSON 对象")
	}
	if err := json.Unmarshal([]byte(metadata[0]), &in); err != nil || in == nil {
		return nil, nil, resource.InvalidCode("kb_form_invalid", "知识库 metadata 必须为 JSON 对象").WithCause(err)
	}
	files := r.MultipartForm.File["avatar"]
	if len(files) != 1 {
		return nil, nil, resource.InvalidCode("kb_avatar_invalid", "请选择一张图标图片")
	}
	if files[0].Size > avatarUploadLimit {
		return nil, nil, resource.InvalidCode("kb_avatar_too_large", "图标大小不能超过 1 MiB")
	}
	file, err := files[0].Open()
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, avatarUploadLimit+1))
	if err != nil {
		return nil, nil, err
	}
	avatar, err := readAvatar(data)
	return in, avatar, err
}

func (s *Service) saveWithAvatar(ctx context.Context, actor, id, match string, in resource.Object, avatar *avatarChange) (resource.Object, error) {
	if err := s.stageAvatar(ctx, id, in, avatar, "storage_unavailable"); err != nil {
		return nil, err
	}
	saved, err := s.cases.SaveAdmin(ctx, adminSaveInput{actor: actor, id: id, match: match, fields: in})
	s.finishAvatar(ctx, avatar, err)
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, saved)
}

func (s *Service) saveUserWithAvatar(ctx context.Context, actor, id, match string, in resource.Object, avatar *avatarChange) (resource.Object, error) {
	if avatar != nil && id != "" {
		if err := (catalogStore{s.store.Pool}).Snapshot(ctx, func(v catalogView) error {
			_, err := ownedState(ctx, v, actor, id)
			return err
		}); err != nil {
			return nil, err
		}
	}
	if err := s.stageAvatar(ctx, id, in, avatar, "kb_avatar_unavailable"); err != nil {
		return nil, err
	}
	out, err := s.cases.SaveMember(ctx, memberSaveInput{actor: actor, id: id, match: match, fields: in})
	s.finishAvatar(ctx, avatar, err)
	if err != nil {
		return nil, err
	}
	if !resource.Pending(out) {
		if err = s.decoratePermissions(ctx, out, actor); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) stageAvatar(ctx context.Context, id string, in resource.Object, avatar *avatarChange, unavailable string) error {
	delete(in, avatarChangeKey)
	if avatar == nil {
		return nil
	}
	if id != "" {
		imported, err := resource.Imported(ctx, s.store.Pool, "kb", id)
		if err != nil {
			return err
		}
		if imported {
			return resource.ImportedReadOnly
		}
	}
	if s.storage == nil {
		return web.Reject(503, unavailable, "图标存储不可用")
	}
	if len(avatar.data) > 0 {
		avatar.key = "knowledge-bases/avatars/" + resource.ID()
		if err := s.storage.Put(ctx, avatar.key, avatar.data, avatar.mime); err != nil {
			s.discardUnusedAvatar(ctx, avatar.key)
			return err
		}
	}
	in[avatarChangeKey] = avatar
	return nil
}

func (s *Service) finishAvatar(ctx context.Context, avatar *avatarChange, err error) {
	if avatar == nil {
		return
	}
	if err != nil && avatar.key != "" {
		s.discardUnusedAvatar(ctx, avatar.key)
	} else if err == nil && avatar.old != "" {
		s.discardUnusedAvatar(ctx, avatar.old)
	}
}

func (s *Service) discardUnusedAvatar(ctx context.Context, key string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	// Save can commit before its final response read fails. Never delete a referenced
	// object, including an image shared by another (or soft-deleted) kb.
	referenced, err := pgkb.Live(s.store.Pool).AvatarReferenced(cleanup, key)
	if err != nil {
		slog.With("error", err, "module", "kb").WarnContext(cleanup, "检查知识库图标引用失败")
		return
	}
	if !referenced {
		if err := s.storage.Delete(cleanup, key); err != nil {
			slog.With("error", err, "module", "kb").WarnContext(cleanup, "清理知识库图标失败")
		}
	}
}
