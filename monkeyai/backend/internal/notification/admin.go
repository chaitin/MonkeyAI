package notification

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/notification/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/rootgroup"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (s *Service) RegisterAdmin(router chi.Router) {
	router.Post("/notifications/images/upload", s.uploadImage)
	api := routes(router)
	api.Post("/notifications/create", s.create)
	api.Request(http.MethodGet, "/notifications/list", http.StatusOK, s.listAdmin)
	api.Request(http.MethodGet, "/notifications/detail", http.StatusOK, s.adminDetail)
	api.Request(http.MethodGet, "/notifications/recipients/list", http.StatusOK, s.listRecipients)
	api.Bind(http.MethodPatch, "/notifications/edit", http.StatusNoContent, s.edit)
	api.Bind(http.MethodDelete, "/notifications/delete", http.StatusNoContent, s.remove)
}

type announcement struct {
	RequestID string   `json:"request_id"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	UserIDs   []string `json:"user_ids"`
	GroupIDs  []string `json:"group_ids"`
}

type publication struct {
	ID             string    `json:"id"`
	RecipientCount int64     `json:"recipient_count"`
	CreatedAt      time.Time `json:"created_at"`
}

func normalizeIDs(ids []string) ([]string, error) {
	for i, raw := range ids {
		id, err := parseID(raw)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

func (in *announcement) normalize(publicURL string) (string, error) {
	in.RequestID = strings.TrimSpace(in.RequestID)
	if in.RequestID == "" || utf8.RuneCountInString(in.RequestID) > 128 || strings.ContainsRune(in.RequestID, 0) {
		return "", web.BadRequest("notification_request_id")
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	if err := validateTitle(in.Title); err != nil {
		return "", err
	}
	if err := validateBody(in.Body, publicURL); err != nil {
		return "", err
	}
	if in.UserIDs == nil || in.GroupIDs == nil || len(in.UserIDs)+len(in.GroupIDs) == 0 {
		return "", web.BadRequest("notification_selection")
	}
	var err error
	if in.UserIDs, err = normalizeIDs(in.UserIDs); err != nil {
		return "", err
	}
	if in.GroupIDs, err = normalizeIDs(in.GroupIDs); err != nil {
		return "", err
	}
	payload, err := json.Marshal(struct {
		Title, Body   string
		Users, Groups []string
	}{in.Title, in.Body, in.UserIDs, in.GroupIDs})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(payload)
	return hex.EncodeToString(hash[:]), nil
}

func (s *Service) create(ctx context.Context, in announcement) (publication, error) {
	digest, err := in.normalize(s.publicURL)
	if err != nil {
		return publication{}, err
	}
	actor := currentUser(ctx)
	var out publication
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		inserted, err := q.Publish(ctx, sqlc.PublishParams{ActorID: actor, RequestID: in.RequestID, Digest: digest, Title: in.Title, Body: in.Body})
		if errors.Is(err, pgx.ErrNoRows) {
			// Separate statement sees the winner after ON CONFLICT waited for its commit.
			prior, err := q.Publication(ctx, sqlc.PublicationParams{ActorID: actor, RequestID: in.RequestID})
			if err != nil {
				return err
			}
			if prior.Digest != digest {
				return web.Reject(http.StatusConflict, "idempotency_conflict", "该请求 ID 已用于不同的公告内容或接收范围")
			}
			out = publication{prior.ID, prior.RecipientCount, prior.CreatedAt}
			return nil
		}
		if err != nil {
			return err
		}
		groups := in.GroupIDs
		everyone := len(groups) > 0 && groups[0] == rootgroup.ID // sorted UUIDs, zero comes first
		if everyone {
			groups = groups[1:]
		}
		count, err := q.Deliver(ctx, sqlc.DeliverParams{NotificationID: inserted.ID, UserIds: in.UserIDs, GroupIds: groups, Everyone: everyone})
		if err != nil {
			return err
		}
		if count == 0 {
			return web.BadRequest("notification_recipients")
		}
		out = publication{inserted.ID, count, inserted.CreatedAt}
		return nil
	})
	return out, err
}

func (s *Service) listAdmin(r *http.Request) (page[sqlc.ListAdminRow], error) {
	var out page[sqlc.ListAdminRow]
	p, kind, err := listFilters(r)
	if err != nil {
		return out, err
	}
	query := r.URL.Query()
	if len(query["recipient_id"]) > 1 {
		return out, web.BadRequest("invalid_request")
	}
	recipientID := query.Get("recipient_id")
	if recipientID != "" {
		id, err := uuid.Parse(recipientID)
		if err != nil || len(recipientID) != 36 {
			return out, web.BadRequest("invalid_request").WithCause(err)
		}
		recipientID = id.String()
	}
	keyword := strings.TrimSpace(query.Get("keyword"))
	if !utf8.ValidString(keyword) || strings.ContainsRune(keyword, 0) {
		return out, web.BadRequest("invalid_request")
	}
	ctx := r.Context()
	out.pagination = p
	err = s.snapshot(ctx, func(q *sqlc.Queries) error {
		var err error
		out.Items, err = q.ListAdmin(ctx, sqlc.ListAdminParams{Kind: kind, Keyword: keyword, RecipientID: recipientID, PageLimit: int32(p.PageSize), PageOffset: p.offset()})
		if err != nil {
			return err
		}
		out.Total, err = q.CountAdmin(ctx, sqlc.CountAdminParams{Kind: kind, Keyword: keyword, RecipientID: recipientID})
		return err
	})
	return out, err
}

func (s *Service) adminDetail(r *http.Request) (sqlc.AdminDetailRow, error) {
	id, err := parseID(r.URL.Query().Get("id"))
	if err != nil {
		return sqlc.AdminDetailRow{}, err
	}
	return sqlc.New(s.pool).AdminDetail(r.Context(), id)
}

func (s *Service) listRecipients(r *http.Request) (page[sqlc.RecipientsRow], error) {
	var out page[sqlc.RecipientsRow]
	id, err := parseID(r.URL.Query().Get("id"))
	if err != nil {
		return out, err
	}
	p, err := pageParams(r)
	if err != nil {
		return out, err
	}
	ctx := r.Context()
	out.pagination = p
	err = s.snapshot(ctx, func(q *sqlc.Queries) error {
		var err error
		out.Total, err = q.CountRecipients(ctx, id)
		if err != nil {
			return err
		}
		out.Items, err = q.Recipients(ctx, sqlc.RecipientsParams{NotificationID: id, PageLimit: int32(p.PageSize), PageOffset: p.offset()})
		return err
	})
	return out, err
}

// OptionalText treats explicit null as empty (invalid), distinct from an omitted field.
type OptionalText struct{ Value *string }

func (field *OptionalText) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	field.Value = new(strings.TrimSpace(s))
	return nil
}

type changes struct {
	ID    string       `json:"id"`
	Title OptionalText `json:"title"`
	Body  OptionalText `json:"body"`
}

func (s *Service) edit(ctx context.Context, in changes) (struct{}, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return struct{}{}, err
	}
	title, body := in.Title.Value, in.Body.Value
	if title == nil && body == nil {
		return struct{}{}, web.BadRequest("notification_changes")
	}
	if title != nil {
		if err := validateTitle(*title); err != nil {
			return struct{}{}, err
		}
	}
	if body != nil {
		if err := validateBody(*body, s.publicURL); err != nil {
			return struct{}{}, err
		}
	}
	count, err := sqlc.New(s.pool).Edit(ctx, sqlc.EditParams{ID: id, Title: title, Body: body})
	if err == nil && count == 0 {
		return struct{}{}, pgx.ErrNoRows
	}
	return struct{}{}, err
}

type deletion struct {
	ID string `json:"id"`
}

func (s *Service) remove(ctx context.Context, in deletion) (struct{}, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return struct{}{}, err
	}
	count, err := sqlc.New(s.pool).Delete(ctx, id)
	if err == nil && count == 0 {
		return struct{}{}, pgx.ErrNoRows
	}
	return struct{}{}, err
}
