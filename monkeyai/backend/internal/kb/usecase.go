package kb

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/upstream"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/usecase"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/logging"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

type documentInput struct {
	actor, kbID, docID string
}

type UseCases struct {
	UpdateDocument         updateHandler
	UpdateAdminDocument    updateHandler
	updateInternalDocument updateHandler
	GetDocument            usecase.Handler[documentInput, resource.Object]
	GetAdminDocument       usecase.Handler[documentInput, resource.Object]
}

func newUseCases(p policy, agentDocument func(resource.Object) resource.Object) UseCases {
	if p.store == nil || agentDocument == nil {
		panic("文档用例缺少仓储或成员投影")
	}
	return UseCases{
		UpdateDocument:         p.updateCommand(authorizeMemberUpdate),
		UpdateAdminDocument:    p.updateCommand(authorizeAdminUpdate),
		updateInternalDocument: p.updateCommand(authorizeInternalUpdate),
		GetDocument: usecase.Query(p.readMemberDocument, func(d kbstore.Document) resource.Object {
			return agentDocument(documentFields(d))
		}),
		GetAdminDocument: usecase.Query(p.readAdminDocument, func(d kbstore.Document) resource.Object {
			return publicDocument(documentFields(d))
		}),
	}
}

func documentError(ctx context.Context, failure *web.Error) error {
	// 5xx 由 HTTP/MCP 入口记录。带原因的 4xx 只补充响应日志，不改变对外提示。
	if failure.Cause == nil || failure.Status >= http.StatusInternalServerError {
		return failure
	}
	logging.ResponseDetail(ctx, "知识库文档操作失败", upstream.LogCause(web.Cause(failure)))
	if failure.Status == http.StatusNotFound {
		// WithCause 返回副本，同时保留旧调用方的 errors.Is 判定。
		return errors.Join(failure, resource.NotFound)
	}
	return failure
}

// 与旧 to_jsonb 的可空字段、时间精度和数字类型保持一致。
func documentFields(d kbstore.Document) resource.Object {
	str := func(v *string) any {
		if v == nil {
			return nil
		}
		return *v
	}
	stamp := func(v *time.Time) any {
		if v == nil {
			return nil
		}
		return v.UTC().Format("2006-01-02T15:04:05.999999-07:00")
	}
	return resource.Object{
		"id": d.ID, "kb_id": d.KBID, "parent_id": str(d.ParentID), "node_type": d.NodeType, "position": d.Position,
		"title": d.Title, "source_type": d.SourceType, "content": d.Content, "file_name": str(d.FileName),
		"mime_type": str(d.MimeType), "file_type": str(d.FileType), "size_bytes": float64(d.SizeBytes),
		"status": d.Status, "error_message": str(d.ErrorMessage), "chunk_count": float64(d.ChunkCount),
		"revision": float64(d.Revision), "learned_at": stamp(d.LearnedAt), "created_at": stamp(&d.CreatedAt),
		"updated_at": stamp(&d.UpdatedAt), "updated_by_user_id": str(d.UpdatedByUserID),
		"content_updated_at": stamp(d.ContentUpdatedAt), "has_original": d.HasOriginal,
	}
}
