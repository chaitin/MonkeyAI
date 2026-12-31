package kb

import (
	"context"
	"fmt"
	"net/http"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (s *Service) ReadGrants(ctx context.Context, db resource.Queryer, id string) (resource.Object, error) {
	v := bindView(db)
	if err := requireAdmin(ctx, v, adminID(ctx)); err != nil {
		return nil, err
	}
	return readResource(ctx, v, id)
}

func (s *Service) LockGrants(ctx context.Context, tx pgx.Tx, id string) (resource.Object, error) {
	state, role, err := pgkb.LockAdmin(ctx, tx, adminID(ctx), id)
	if err != nil {
		return nil, err
	}
	if role != "admin" {
		return nil, resource.NotFound
	}
	return resource.Object{"ownership_type": state.OwnershipType, "revision": state.Revision}, nil
}

func (s *Service) TouchGrants(ctx context.Context, tx pgx.Tx, id string) error {
	return pgkb.New(tx).TouchResource(ctx, id)
}

func (s *Service) LockOwned(ctx context.Context, tx pgx.Tx, id, actor string) error {
	state, err := pgkb.New(tx).LockResourceState(ctx, id)
	if err != nil {
		return err
	}
	if !ownedBy(state.KnowledgeBase, actor) {
		return resource.NotFound
	}
	return nil
}

func (s *Service) TouchShared(ctx context.Context, tx pgx.Tx, id string) error {
	q := pgkb.New(tx)
	state, err := q.LockResourceState(ctx, id)
	if err != nil {
		return err
	}
	if err = q.TouchResource(ctx, state.ID); err != nil {
		return err
	}
	return resource.AdvanceDraftMatch(ctx, tx, "kb", state.ID, int64(state.Revision))
}

// Personal grant management is reserved for the owner, never content editors.
func (s *Service) registerPersonalGrants(r chi.Router) {
	r.Get("/kb/permissions/list", func(w http.ResponseWriter, r *http.Request) {
		user, _ := identity.UserFromContext(r.Context())
		id := r.URL.Query().Get("kb_id")
		tx, err := s.store.Pool.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		defer tx.Rollback(r.Context())
		item, err := ownedState(r.Context(), bindView(tx), user.ID, id)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		out := resource.Object{}
		grants := []resource.Object{}
		if item != nil {
			grants, err = resource.Grants(r.Context(), tx, "kb", id)
			if err != nil {
				resource.Fail(r.Context(), w, err)
				return
			}
			out["revision"] = item.Revision
		}
		pending, err := resource.PendingShares(r.Context(), tx, user.ID, "kb", id, grants)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		out["grants"], out["pending_shares"] = grants, pending
		resource.ETag(w, out)
		w.Header().Set("Cache-Control", "private, no-store")
		resource.JSON(r.Context(), w, 200, out)
	})
	r.Put("/kb/permissions/update", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			KbID   string            `json:"kb_id"`
			Grants []resource.Object `json:"grants"`
		}
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		if input.Grants == nil {
			resource.Fail(r.Context(), w, resource.Invalid("grants 必须为数组，清空授权请传空数组"))
			return
		}
		user, _ := identity.UserFromContext(r.Context())
		tx, err := s.store.Pool.Begin(r.Context())
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		defer rollback(r.Context(), tx, input.KbID)
		if err = resource.LockReviewOwner(r.Context(), tx, user.ID); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		item, err := pgkb.New(tx).LockResourceState(r.Context(), input.KbID)
		if err == nil && (item.OwnershipType != "user" || item.OwnerUserID != user.ID) {
			err = resource.NotFound
		}
		if err == nil && r.Header.Get("If-Match") == "" {
			err = web.Reject(428, "precondition_required", "修改授权需要 If-Match")
		}
		if err == nil && r.Header.Get("If-Match") != fmt.Sprintf(`"%v"`, item.Revision) {
			err = resource.Conflict
		}
		var pending resource.Object
		if err == nil {
			pending, err = resource.ReviewKbGrants(r.Context(), tx, input.KbID, user.ID, input.Grants)
		}
		if err == nil {
			err = s.TouchShared(r.Context(), tx, input.KbID)
		}
		if err == nil {
			err = resource.Audit(r.Context(), tx, user.ID, "kb", input.KbID, "grants")
		}
		var updated resource.Object
		if err == nil {
			updated, err = readResource(r.Context(), bindView(tx), input.KbID)
		}
		if err == nil {
			err = tx.Commit(r.Context())
		}
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		if pending != nil {
			status := resource.ShareResponseStatus(pending)
			if status == http.StatusOK {
				resource.ETag(w, updated)
				pending["grants"] = updated["grants"]
				pending["revision"] = updated["revision"]
			}
			resource.JSON(r.Context(), w, status, pending)
			return
		}
		resource.ETag(w, updated)
		resource.JSON(r.Context(), w, 200, resource.Object{"grants": updated["grants"], "revision": updated["revision"]})
	})
}
