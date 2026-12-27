package kb

import (
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/usecase"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

type documentInput struct {
	actor, kbID, docID string
}

type UseCases struct {
	GetDocument      usecase.Handler[documentInput, resource.Object]
	GetAdminDocument usecase.Handler[documentInput, resource.Object]
}

func newUseCases(p policy, agentDocument func(resource.Object) resource.Object) UseCases {
	return UseCases{
		GetDocument: usecase.Query(p.readMemberDocument, func(d kbstore.Document) resource.Object {
			return agentDocument(documentFields(d))
		}),
		GetAdminDocument: usecase.Query(p.readAdminDocument, func(d kbstore.Document) resource.Object {
			return publicDocument(documentFields(d))
		}),
	}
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
