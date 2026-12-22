package notification

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"uuid"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/notification/sqlc"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	storage   ImageStorage
	pool      *pgxpool.Pool
	publicURL string
}

func NewService(pool *pgxpool.Pool, publicURL string) *Service {
	return &Service{pool: pool, publicURL: publicURL}
}

func routes(router chi.Router) *web.Router {
	return web.Routes(router.With(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			next.ServeHTTP(w, r)
		})
	})).WithErrorMapper(func(err error) *web.Error {
		if errors.Is(err, pgx.ErrNoRows) {
			return web.Reject(http.StatusNotFound, "not_found", "通知不存在或无权访问")
		}
		return nil
	})
}

func currentUser(ctx context.Context) string {
	user, _ := identity.UserFromContext(ctx)
	return user.ID
}

func parseID(raw string) (string, error) {
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 {
		return "", web.BadRequest("notification_id").WithCause(err)
	}
	return id.String(), nil
}

type pagination struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

func (p pagination) offset() int32 { return int32((p.Page - 1) * p.PageSize) }

type page[T any] struct {
	pagination
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

func pageParams(r *http.Request) (pagination, error) {
	number, size, err := web.TablePageParams(r)
	if err != nil || size > 100 {
		return pagination{}, web.BadRequest("notification_page").WithCause(err)
	}
	return pagination{number, size}, nil
}

func listFilters(r *http.Request) (pagination, string, error) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	switch kind {
	case "", "announcement", "approval", "feedback":
	default:
		return pagination{}, "", web.BadRequest("notification_kind")
	}
	p, err := pageParams(r)
	return p, kind, err
}

// Read items and the count from one snapshot even during publication or deletion.
func (s *Service) snapshot(ctx context.Context, read func(*sqlc.Queries) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return read(sqlc.New(tx))
	})
}
