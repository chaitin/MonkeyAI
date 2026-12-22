package notification

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/notification/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/go-chi/chi/v5"
	_ "golang.org/x/image/webp"
)

type ImageStorage interface {
	Put(context.Context, string, []byte, string) error
	Get(context.Context, string) (io.ReadCloser, error)
}

func imageFailure(ctx context.Context, w http.ResponseWriter, err error) {
	failure, ok := errors.AsType[*web.Error](err)
	if !ok {
		failure = web.Internal("resource_error").WithCause(err)
	}
	if failure.Status >= 500 {
		slog.With("error", web.Cause(err)).ErrorContext(ctx, "处理通知图片失败")
	}
	web.JSON(ctx, w, failure.Status, map[string]any{"error": web.Body(ctx, failure.Code, failure.Message)})
}

const notificationImageLimit = 10 << 20
const imagePrefix = "/api/notifications/images/"

var imageName = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.(png|jpeg|webp)$`)
var imageSlots = make(chan struct{}, 4)

func (s *Service) WithStorage(storage ImageStorage) *Service { s.storage = storage; return s }

func decodeImage(data []byte) (string, error) {
	if len(data) == 0 || len(data) > notificationImageLimit {
		return "", web.BadRequest("invalid_image")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", web.BadRequest("invalid_image").WithCause(err)
	}
	if (format != "png" && format != "jpeg" && format != "webp") || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 25_000_000 {
		return "", web.BadRequest("invalid_image")
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return "", web.BadRequest("invalid_image").WithCause(err)
	}
	return format, nil
}

func (s *Service) imageURL(name string) (string, error) {
	base, err := url.Parse(s.publicURL)
	if err != nil {
		return "", web.BadRequest("notification_image").WithCause(err)
	}
	if base.Scheme != "https" || base.Host == "" || base.User != nil {
		return "", web.BadRequest("notification_image")
	}
	return "https://" + base.Host + imagePrefix + name, nil
}

func (s *Service) uploadImage(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	fail := func(err error) { imageFailure(ctx, w, err) }
	user, ok := identity.UserFromContext(ctx)
	if !ok || user.Role != "admin" {
		fail(web.Reject(403, "forbidden", "仅管理员可上传通知图片"))
		return
	}
	if s.storage == nil {
		fail(web.Internal("resource_error"))
		return
	}
	if _, err := s.imageURL("probe.png"); err != nil {
		fail(err)
		return
	}
	select {
	case imageSlots <- struct{}{}:
		defer func() { <-imageSlots }()
	default:
		fail(web.Reject(429, "rate_limited", "图片上传繁忙，请稍后重试"))
		return
	}
	controller := http.NewResponseController(w)
	if err := controller.SetReadDeadline(time.Now().Add(30 * time.Second)); err == nil {
		defer controller.SetReadDeadline(time.Time{})
	}
	r.Body = http.MaxBytesReader(w, r.Body, notificationImageLimit+(64<<10))
	err := r.ParseMultipartForm(1 << 20)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		fail(web.BadRequest("invalid_image").WithCause(err))
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) != 1 || len(r.MultipartForm.File) != 1 || files[0].Size > notificationImageLimit {
		fail(web.BadRequest("invalid_image"))
		return
	}
	file, err := files[0].Open()
	if err != nil {
		fail(err)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, notificationImageLimit+1))
	if err != nil {
		fail(err)
		return
	}
	format, err := decodeImage(data)
	if err != nil {
		fail(err)
		return
	}
	name := uuid.New().String() + "." + format
	target, err := s.imageURL(name)
	if err != nil {
		fail(err)
		return
	}
	if err = s.storage.Put(ctx, "notifications/images/"+name, data, "image/"+format); err != nil {
		fail(err)
		return
	}
	web.JSON(ctx, w, http.StatusCreated, map[string]string{"url": target})
}

// Administrators can preview draft images. Members can only read images referenced
// by a currently visible notification delivered to them; reading never marks it read.
func (s *Service) ServeImage(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	name := chi.URLParam(r, "name")
	user, ok := identity.UserFromContext(ctx)
	if !ok || !imageName.MatchString(name) {
		imageFailure(ctx, w, web.Reject(404, "not_found", "图片不存在"))
		return
	}
	if _, err := s.imageURL(name); err != nil {
		imageFailure(ctx, w, err)
		return
	}
	if user.Role != "admin" {
		bodies, err := sqlc.New(s.pool).ImageCandidates(ctx, sqlc.ImageCandidatesParams{UserID: user.ID, ImageName: name})
		if err != nil {
			imageFailure(ctx, w, err)
			return
		}
		allowed := false
		for _, body := range bodies {
			if referencesImage(body, s.publicURL, imagePrefix+name) {
				allowed = true
				break
			}
		}
		if !allowed {
			imageFailure(ctx, w, web.Reject(404, "not_found", "图片不存在"))
			return
		}
	}
	if s.storage == nil {
		imageFailure(ctx, w, web.Internal("resource_error"))
		return
	}
	body, err := s.storage.Get(ctx, "notifications/images/"+name)
	if err != nil {
		if _, ok := errors.AsType[*types.NoSuchKey](err); ok {
			imageFailure(ctx, w, web.Reject(404, "not_found", "图片不可用").WithCause(err))
		} else {
			imageFailure(ctx, w, err)
		}
		return
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, notificationImageLimit+1))
	if err != nil {
		imageFailure(ctx, w, err)
		return
	}
	if len(data) > notificationImageLimit {
		imageFailure(ctx, w, web.Internal("resource_error"))
		return
	}
	w.Header().Set("Content-Type", "image/"+name[strings.LastIndexByte(name, '.')+1:])
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if _, err = w.Write(data); err != nil {
		slog.With("error", err).WarnContext(ctx, "传输通知图片失败")
	}
}
