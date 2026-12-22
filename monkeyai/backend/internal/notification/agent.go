package notification

import (
	"net/http"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/notification/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (s *Service) RegisterAgent(router chi.Router) {
	api := routes(router)
	api.Request(http.MethodGet, "/notifications/list", http.StatusOK, s.listMine)
	api.Request(http.MethodGet, "/notifications/detail", http.StatusOK, s.open)
	api.Request(http.MethodGet, "/notifications/stats", http.StatusOK, s.stats)
	api.Request(http.MethodPut, "/notifications/read-all", http.StatusOK, s.readAll)
}

func (s *Service) listMine(r *http.Request) (page[sqlc.ListMineRow], error) {
	var out page[sqlc.ListMineRow]
	if r.URL.Query().Has("user_id") {
		return out, web.BadRequest("invalid_request")
	}
	p, kind, err := listFilters(r)
	if err != nil {
		return out, err
	}
	ctx := r.Context()
	user := currentUser(ctx)
	out.pagination = p
	err = s.snapshot(ctx, func(q *sqlc.Queries) error {
		var err error
		out.Items, err = q.ListMine(ctx, sqlc.ListMineParams{Kind: kind, UserID: user, PageLimit: int32(p.PageSize), PageOffset: p.offset()})
		if err != nil {
			return err
		}
		out.Total, err = q.CountMine(ctx, sqlc.CountMineParams{Kind: kind, UserID: user})
		return err
	})
	return out, err
}

func (s *Service) open(r *http.Request) (sqlc.MyDetailRow, error) {
	var out sqlc.MyDetailRow
	if r.URL.Query().Has("user_id") {
		return out, web.BadRequest("invalid_request")
	}
	id, err := parseID(r.URL.Query().Get("id"))
	if err != nil {
		return out, err
	}
	ctx := r.Context()
	user := currentUser(ctx)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		row, err := q.MyDetail(ctx, sqlc.MyDetailParams{ID: id, UserID: user})
		if err != nil {
			return err
		}
		if row.ReadAt == nil {
			row.ReadAt, err = q.MarkRead(ctx, sqlc.MarkReadParams{NotificationID: id, UserID: user})
			if err != nil {
				return err
			}
		}
		out = row
		return nil
	})
	return out, err
}

type readResult struct {
	UpdatedCount int64 `json:"updated_count"`
}

func (s *Service) readAll(r *http.Request) (readResult, error) {
	if r.ContentLength != 0 || r.URL.Query().Has("user_id") {
		return readResult{}, web.BadRequest("invalid_request")
	}
	n, err := sqlc.New(s.pool).ReadAll(r.Context(), currentUser(r.Context()))
	return readResult{n}, err
}

type statsResult struct {
	UnreadCount int64 `json:"unread_count"`
}

func (s *Service) stats(r *http.Request) (statsResult, error) {
	if r.URL.Query().Has("user_id") {
		return statsResult{}, web.BadRequest("invalid_request")
	}
	ctx := r.Context()
	n, err := sqlc.New(s.pool).CountUnreadMine(ctx, currentUser(ctx))
	return statsResult{UnreadCount: n}, err
}
