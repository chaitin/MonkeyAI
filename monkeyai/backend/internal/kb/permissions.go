package kb

import (
	"context"
	"net/http"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

type Permissions struct {
	EffectiveAccessLevel   string `json:"effective_access_level"`
	CanRead                bool   `json:"can_read"`
	CanWriteContent        bool   `json:"can_write_content"`
	CanManagePermissions   bool   `json:"can_manage_permissions"`
	CanManageKnowledgeBase bool   `json:"can_manage_knowledge_base"`
	CanDeleteKnowledgeBase bool   `json:"can_delete_knowledge_base"`
}

func requireContentWrite(ctx context.Context, tx pgx.Tx, kbID, actor string) error {
	if actor == "" {
		return nil
	}
	item, err := pgkb.New(tx).LockResourceState(ctx, kbID)
	if err != nil {
		return err
	}
	return checkLockedWrite(ctx, tx, item.KnowledgeBase, actor)
}

// 复用本事务已锁定的库。空主体仅保留给已有的受信管理和内部调用。
func checkLockedWrite(ctx context.Context, tx pgx.Tx, kb kbstore.KnowledgeBase, actor string) error {
	if actor == "" {
		return nil
	}
	p, err := contentPermissions(ctx, bindView(tx), kb, actor)
	if err != nil {
		return err
	}
	if !p.CanRead {
		return resource.NotFound
	}
	if !p.CanWriteContent {
		return web.Reject(http.StatusForbidden, "kb_write_forbidden", "知识库仅有只读权限")
	}
	return nil
}

func (s *Service) memberPermissions(ctx context.Context, id, actor string) (Permissions, error) {
	var p Permissions
	err := catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
		book, err := v.KnowledgeBase(ctx, id)
		if err != nil {
			return err
		}
		p, err = contentPermissions(ctx, v, book, actor)
		return err
	})
	if err != nil {
		return Permissions{}, err
	}
	return p, nil
}

func (s *Service) decoratePermissions(ctx context.Context, item resource.Object, actor string) error {
	p, err := s.memberPermissions(ctx, item.String("id"), actor)
	if err != nil {
		return err
	}
	item["permissions"] = p
	return nil
}

func checkDocumentVersion(current resource.Object, expected int64) error {
	return checkRevision(objectInt64(current["revision"]), expected)
}

func checkRevision(current, expected int64) error {
	if expected < 0 {
		return resource.Invalid("文档版本无效")
	}
	if expected != 0 && expected != current {
		return revisionConflict()
	}
	return nil
}

func revisionConflict() error {
	return resource.Reject(412, "document_revision_conflict", "文档已更新，请刷新后重试")
}

func recordContentChange(ctx context.Context, tx pgx.Tx, actor, kbID, documentID, action string) error {
	if actor == "" {
		if user, ok := identity.UserFromContext(ctx); ok {
			actor = user.ID
		}
	}
	return auditDocument(ctx, tx, actor, kbID, documentID, action)
}

func requireDocumentVersion(ctx context.Context, q resource.Queryer, current kbstore.DocumentState, actor string, expected int64) error {
	if err := checkRevision(int64(current.Revision), expected); err != nil {
		return err
	}
	if actor == "" || expected > 0 {
		return nil
	}
	item, err := pgkb.Read(q).KnowledgeBase(ctx, current.KBID)
	if err != nil {
		return err
	}
	if item.OwnershipType == "user" && item.OwnerUserID == actor {
		return nil
	}
	return web.Reject(428, "precondition_required", "请先读取文档并提供 expected_revision")
}

// Metadata and tree edits also invalidate stale editors. If they invalidate an
// in-flight learning snapshot, replace that job rather than leaving it stranded.
func bumpDocumentVersion(ctx context.Context, tx pgx.Tx, current kbstore.DocumentState) error {
	queries := pgkb.New(tx)
	id, previous := current.ID, current.Revision
	revision, err := queries.DocumentRevision(ctx, current.KBID, id)
	if err != nil || revision != previous {
		return err
	}
	if err = queries.BumpKbDocumentRevision(ctx, kbstore.Revision{ID: id, Revision: previous}); err != nil {
		return err
	}
	if current.NodeType == "folder" || (current.Status != "pending" && current.Status != "learning") {
		return nil
	}
	if err = queries.CancelKbLearningJobsByDocument(ctx, &id); err != nil {
		return err
	}
	binding, err := queries.GetKbEmbedding(ctx, current.KBID)
	if err != nil {
		return err
	}
	modelID, dimension := embeddingBindingTarget(binding.EmbeddingModelID, binding.EmbeddingDimension)
	return createKbDocumentJob(ctx, queries, current.KBID, id, OperationRelearn, previous+1, modelID, dimension)
}

// Embedding requests may outlive a grant. Recheck before returning retrieved text.
func (s *Service) searchWithPermissionRecheck(ctx context.Context, actor string, accessible []resource.Object, input SearchInput, includeOriginalURL bool) (SearchResponse, error) {
	response, err := s.searchFor(ctx, actor, accessible, input)
	if err != nil {
		return SearchResponse{}, err
	}
	seen := map[string]bool{}
	var ids []string
	for _, result := range response.Items {
		id := result.String("kb_id")
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if err := s.recheckSearch(ctx, actor, ids); err != nil {
		return SearchResponse{}, err
	}
	for _, result := range response.Items {
		if includeOriginalURL {
			result["url"] = s.originalAssetURL(result, result.String("document_id"), result.Bool("has_original"))
		}
		delete(result, "has_original")
	}
	return response, nil
}

func (s *Service) recheckSearch(ctx context.Context, actor string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
		return checkSearch(ctx, v, actor, ids)
	})
}
func checkSearch(ctx context.Context, v catalogView, actor string, ids []string) error {
	active, err := v.ActorActive(ctx, actor)
	if err != nil {
		return err
	}
	if !active {
		return resource.NotFound
	}
	books, err := v.KnowledgeBases(ctx, ids)
	if err != nil {
		return err
	}
	rights, err := searchPermissions(ctx, v, actor, books)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !rights[id].CanRead {
			return resource.NotFound
		}
	}
	return nil
}
