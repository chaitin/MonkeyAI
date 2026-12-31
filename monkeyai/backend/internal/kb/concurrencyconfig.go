package kb

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/kb/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type concurrencyConfig struct {
	Learning int `json:"learning_concurrency"`
	Image    int `json:"image_concurrency"`
}

func (c concurrencyConfig) validate() error {
	if c.Learning < 1 || c.Learning > 20 || c.Image < 1 || c.Image > 20 {
		return resource.Invalid("学习任务和图片识别并发数必须为1至20的整数")
	}
	return nil
}

func readConcurrency(ctx context.Context, q *sqlc.Queries) (concurrencyConfig, error) {
	config := concurrencyConfig{Learning: 1, Image: 1}
	raw, err := q.GetKnowledgeConcurrency(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		// Preserve the image limit configured before the dedicated settings tab.
		raw, err = q.GetKnowledgeModel(ctx, "vision")
		if errors.Is(err, pgx.ErrNoRows) {
			return config, nil
		}
		if err != nil {
			return config, err
		}
		_, object, err := knowledgeModel(raw)
		if err != nil {
			return config, err
		}
		config.Image = knowledgeVisionConcurrency(object)
		return config, nil
	}
	if err != nil {
		return config, err
	}
	if err = json.Unmarshal(raw, &config); err != nil {
		return config, err
	}
	return config, config.validate()
}

type kbSettings struct {
	concurrencyConfig
	Limit json.RawMessage `json:"per_user_storage_limit_bytes,omitempty"`
}

func (s *Service) registerConcurrencyConfig(r chi.Router) {
	r.Get("/kb-concurrency", s.handleSettings)
	r.Put("/kb-concurrency", s.handleSettings)
}

func (s *Service) handleSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in kbSettings
	if r.Method == http.MethodPut {
		if err := resource.Decode(w, r, &in); err != nil {
			resource.Fail(ctx, w, err)
			return
		}
		if err := in.validate(); err != nil {
			resource.Fail(ctx, w, err)
			return
		}
		if in.Limit != nil {
			if _, err := parseLimit(in.Limit); err != nil {
				resource.Fail(ctx, w, err)
				return
			}
		}
	}
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		resource.Fail(ctx, w, err)
		return
	}
	defer tx.Rollback(ctx)
	q := sqlc.New(tx)
	if r.Method == http.MethodPut {
		if err = q.KbLockSettings(ctx); err != nil {
			resource.Fail(ctx, w, err)
			return
		}
		raw, err := json.Marshal(in)
		if err != nil {
			resource.Fail(ctx, w, err)
			return
		}
		user, _ := identity.UserFromContext(ctx)
		if err = q.SaveKnowledgeConcurrency(ctx, sqlc.SaveKnowledgeConcurrencyParams{Value: raw, Actor: optionalString(user.ID)}); err != nil {
			resource.Fail(ctx, w, err)
			return
		}
	} else if err = q.KbReadLockSettings(ctx); err != nil {
		resource.Fail(ctx, w, err)
		return
	}
	config, err := readConcurrency(ctx, q)
	if err != nil {
		resource.Fail(ctx, w, err)
		return
	}
	limit, err := storageLimit(ctx, tx)
	if err != nil {
		resource.Fail(ctx, w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		resource.Fail(ctx, w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	resource.JSON(ctx, w, 200, resource.Object{"learning_concurrency": config.Learning, "image_concurrency": config.Image, storageField: limit})
}
