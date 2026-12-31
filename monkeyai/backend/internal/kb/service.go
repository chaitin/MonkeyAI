package kb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/model"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"

	"github.com/jackc/pgx/v5"
)

type Service struct {
	external    *kbstore.ExternalConfig
	cases       UseCases
	modelClient *model.Service
	publicURL   string
	anydoc      AnyDocConfig

	store        *resource.Store
	models       Embedder
	worker       string
	storage      resource.Storage
	vision       ImageDescriber
	imageImports sync.Map
	syncMu       sync.Mutex
}

type Embedder interface {
	EmbedText(context.Context, string, string) (model.EmbeddingResult, error)
}

func NewService(store *resource.Store, models *model.Service) *Service {
	s := &Service{store: store, modelClient: models, worker: resource.ID()}
	if store != nil {
		s.cases = s.newUseCases(policy{store: catalogStore{store.Pool}})
	}
	if models != nil {
		s.models = models
	}
	return s
}

func (s *Service) validate(ctx context.Context, tx pgx.Tx, in, old resource.Object) error {
	if avatar, ok := in[avatarChangeKey].(*avatarChange); ok {
		avatar.old = old.String("avatar_s3_key")
	}
	var modelID string
	var dimension int
	if old.String("id") == "" {
		var err error
		modelID, dimension, err = s.resolveEmbeddingModel(ctx, tx, "")
		if err != nil {
			return err
		}
	}
	return validateFields(in, old, modelID, dimension)
}

func validateFields(in, old resource.Object, modelID string, dimension int) error {
	// 已有索引的模型和维度只能由模型切换流程修改。
	if old.String("id") != "" {
		modelID = old.String("embedding_model_id")
		dimension = int(objectInt64(old["embedding_dimension"]))
	}
	if modelID != "" {
		in["embedding_model_id"] = modelID
		in["embedding_dimension"] = dimension
	} else {
		in["embedding_model_id"] = nil
		in["embedding_dimension"] = nil
	}

	fusion := defaultFusionConfig()
	if old.String("id") != "" {
		fusion = kbFusionConfig(old)
	}
	if raw, ok := in["fusion_config"]; ok {
		validated, err := validateFusionConfig(raw)
		if err != nil {
			return err
		}
		fusion = validated
	}
	in["fusion_config"] = fusion
	if _, provided := in["description"]; !provided {
		in["description"] = old.String("description")
	} else if strings.TrimSpace(in.String("description")) == "" {
		in["description"] = ""
	}
	return nil
}

func applyIndexSummary(item resource.Object, count kbstore.IndexCounts) {
	if key := item.String("avatar_s3_key"); key != "" {
		item["avatar_path"] = "/api/admin/v1/kb/" + item.String("id") + "/avatar?v=" + resource.Hash(key)
	}
	item["document_count"] = count.Total
	item["learned_count"] = count.Learned
	// Existing chunks remain searchable during vector learning or after vector failure.
	item["indexed_count"] = count.Indexed
	decorateRetrievalCapabilities(item)
	summary := resource.Object{"pending": int64(0), "running": int64(0), "failed": int64(0)}
	byOperation := make(map[string]any, len(count.Jobs))
	for operation, counts := range count.Jobs {
		statuses := make(map[string]any, len(counts))
		for status, total := range counts {
			statuses[status] = total
			if previous, ok := summary[status].(int64); ok {
				summary[status] = previous + total
			}
		}
		byOperation[operation] = statuses
	}
	summary["by_operation"] = byOperation
	item["index_job_summary"] = summary
}

func (s *Service) resolveEmbeddingModel(ctx context.Context, q resource.Queryer, requested string) (string, int, error) {
	selected, err := pgkb.Live(q).SelectKbEmbeddingModel(ctx, strings.TrimSpace(requested))
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	return selected.ID, int(selected.Dimension), nil
}

func (s *Service) Get(ctx context.Context, id string) (resource.Object, error) {
	return s.readItem(ctx, func(v catalogView) (resource.Object, error) {
		return readResource(ctx, v, id)
	})
}

func (s *Service) GetAccessible(ctx context.Context, id, userID string) (resource.Object, error) {
	return s.readItem(ctx, func(v catalogView) (resource.Object, error) {
		return readAccessible(ctx, v, id, userID)
	})
}

func readAccessible(ctx context.Context, v catalogView, id, userID string) (resource.Object, error) {
	item, err := v.Resource(ctx, id)
	if err != nil {
		return nil, err
	}
	if !item.Enabled {
		return nil, resource.NotFound
	}
	if err := requireActive(ctx, v, userID); err != nil {
		return nil, err
	}
	rights, err := searchPermissions(ctx, v, userID, []kbstore.KnowledgeBase{item.KnowledgeBase})
	if err != nil {
		return nil, err
	}
	return memberItem(ctx, v, item, rights[item.ID])
}

func (s *Service) CreateUserKB(ctx context.Context, userID string, input resource.Object) (resource.Object, error) {
	return s.saveUserWithAvatar(ctx, userID, "", "", maps.Clone(input), nil)
}

func (s *Service) UpdateUserKB(ctx context.Context, userID, id, match string, input resource.Object) (resource.Object, error) {
	return s.cases.SaveMember(ctx, memberSaveInput{actor: userID, id: strings.TrimSpace(id), match: match, fields: input})
}

func (s *Service) Delete(ctx context.Context, actor, id, match string) error {
	deleted, err := s.cases.Delete(ctx, adminChange{actor: actor, id: id, match: match})
	if err != nil {
		return err
	}
	s.cleanAssets(ctx, deleted)
	return nil
}

func (s *Service) DeleteUserKB(ctx context.Context, actor, id, match string) error {
	id = strings.TrimSpace(id)
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(ctx, tx, id)
	if err = resource.LockReviewOwner(ctx, tx, actor); err != nil {
		return err
	}
	item, err := pgkb.New(tx).LockResourceState(ctx, id)
	if err != nil {
		return err
	}
	if item.OwnershipType != "user" || item.OwnerUserID != actor {
		return resource.NotFound
	}
	if match == "" {
		return web.Reject(http.StatusPreconditionRequired, "precondition_required", "删除需要 If-Match")
	}
	if err = resource.RequireEditable(ctx, tx, "kb", id); err != nil {
		return err
	}
	if match != fmt.Sprintf(`"%v"`, item.Revision) {
		return resource.Conflict
	}
	if err = deleteContents(ctx, tx, id); err != nil {
		return err
	}
	if err = resource.RemoveResourceReviews(ctx, tx, actor, "kb", id); err != nil {
		return err
	}
	if err = pgkb.New(tx).DeleteResource(ctx, id); err != nil {
		return err
	}
	if err = resource.Audit(ctx, tx, actor, "kb", id, "delete"); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	s.cleanAssets(ctx, id)
	return nil
}

func (s *Service) cleanAssets(ctx context.Context, id string) {
	if cleaner, ok := s.storage.(interface {
		DeletePrefix(context.Context, string) error
	}); ok {
		if err := cleaner.DeletePrefix(ctx, assetPrefix(id)); err != nil {
			slog.With("error", err, "kb_id", id).WarnContext(ctx, "知识库已删除，图片目录清理失败")
		}
	}
}

func (s *Service) SetEnabled(ctx context.Context, actor, id, match string, enabled bool) (resource.Object, error) {
	updated, err := s.cases.SetEnabled(ctx, adminChange{actor: actor, id: id, match: match, enabled: enabled})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, updated)
}

func rollback(ctx context.Context, tx pgx.Tx, _ string) {
	_ = tx.Rollback(ctx)
}

func (s *Service) WithStorage(storage resource.Storage) *Service {
	s.storage = storage
	return s
}

// WithPublicURL configures the externally reachable origin for document assets.
func (s *Service) WithPublicURL(publicURL string) *Service {
	s.publicURL = strings.TrimRight(publicURL, "/")
	return s
}
