package query

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	kb "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

func (q *Queries) CreateKbDocument(ctx context.Context, d kb.NewDocument) error {
	return q.apply(ctx, `INSERT INTO knowledge_base_documents(id,kb_id,title,source_type,content,file_name,mime_type,size_bytes,status,created_by_user_id,parent_id,node_type,position,file_type,storage_key) VALUES ($0,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, d.ID, d.KbID, d.Title, d.SourceType, d.Content, d.FileName, d.MimeType, d.SizeBytes, d.Status, d.CreatedByUserID, d.ParentID, d.NodeType, d.Position, d.FileType, d.StorageKey)
}

const documentOrder = " FROM knowledge_base_documents WHERE kb_id=$0 ORDER BY position,created_at,id"

func (q reads) ListKbDocuments(ctx context.Context, id string) ([]kb.Document, error) {
	const columns = documentBase + ", " + documentMetadata + ", COALESCE(OCTET_LENGTH(storage_key),0)>0"
	return collect(ctx, q, func(row storage.Row, d *kb.Document) error {
		return row.Scan(&d.ID, &d.KBID, &d.ParentID, &d.NodeType, &d.Position, &d.Title, &d.SourceType,
			&d.FileName, &d.MimeType, &d.FileType, &d.SizeBytes, &d.Status, &d.ErrorMessage, &d.ChunkCount,
			&d.Revision, &d.LearnedAt, &d.CreatedAt, &d.UpdatedAt, &d.UpdatedByUserID, &d.ContentUpdatedAt, &d.HasOriginal)
	}, "SELECT "+columns+documentOrder, id)
}

// 树操作和学习调度不读取正文、原件地址或文件元数据。
func (q reads) DocumentStates(ctx context.Context, id string) ([]kb.DocumentState, error) {
	return collect(ctx, q, func(row storage.Row, d *kb.DocumentState) error {
		return row.Scan(&d.ID, &d.KBID, &d.ParentID, &d.NodeType, &d.Status, &d.Revision, &d.ChunkCount)
	}, "SELECT id,kb_id,parent_id,node_type,status,revision,chunk_count"+documentOrder, id)
}
func (q reads) CountKbDocumentChildren(ctx context.Context, parent *string) (int64, error) {
	return one[int64](q.row(ctx, "SELECT COUNT(*) FROM knowledge_base_documents WHERE parent_id=$0", parent))
}
func (q reads) NextKbDocumentPosition(ctx context.Context, s kb.Siblings) (float64, error) {
	stmt := "SELECT COALESCE(MAX(position),0)+1000 FROM knowledge_base_documents WHERE kb_id=$0 AND parent_id "
	if s.ParentID == nil {
		return one[float64](q.row(ctx, stmt+"IS NULL", s.KbID))
	}
	return one[float64](q.row(ctx, stmt+"=$1", s.KbID, *s.ParentID))
}
func (q *Queries) MoveKbDocument(ctx context.Context, m kb.Move) error {
	return q.apply(ctx, "UPDATE knowledge_base_documents SET parent_id=$0,position=$1,updated_at=CURRENT_TIMESTAMP WHERE id=$2", m.ParentID, m.Position, m.ID)
}
func (q *Queries) SoftDeleteKbDocument(ctx context.Context, id string) (int64, error) {
	return q.change(ctx, "DELETE FROM knowledge_base_documents WHERE id=$0", id)
}
func (q *Queries) SoftDeleteKbDocumentsByKb(ctx context.Context, id string) error {
	return q.apply(ctx, "DELETE FROM knowledge_base_documents WHERE kb_id=$0", id)
}
func (q *Queries) TouchKbDocumentAuthor(ctx context.Context, a kb.Author) error {
	return q.apply(ctx, "UPDATE knowledge_base_documents SET updated_by_user_id=$0,content_updated_at=CURRENT_TIMESTAMP WHERE id=$1", a.UpdatedByUserID, a.ID)
}
func (q *Queries) BumpKbDocumentRevision(ctx context.Context, a kb.Revision) error {
	return q.apply(ctx, "UPDATE knowledge_base_documents SET revision=revision+1 WHERE id=$0 AND revision=$1", a.ID, a.Revision)
}
func (q *Queries) SetAvatar(ctx context.Context, a kb.Avatar) error {
	return q.apply(ctx, "UPDATE knowledge_bases SET avatar_s3_key=$0 WHERE id=$1", a.AvatarS3Key, a.ID)
}
func (q reads) AvatarReferenced(ctx context.Context, key string) (bool, error) {
	return one[bool](q.row(ctx, "SELECT EXISTS(SELECT 1 FROM knowledge_bases WHERE avatar_s3_key=$0)", key))
}
func (q reads) KbOriginalReferenced(ctx context.Context, key string) (bool, error) {
	return one[bool](q.row(ctx, "SELECT EXISTS(SELECT 1 FROM knowledge_base_documents WHERE storage_key=$0)", key))
}
func (q reads) KbImportActorActive(ctx context.Context, a kb.ImportActor) (bool, error) {
	stmt := "SELECT 1 FROM users WHERE id=$0 AND status='active' AND deleted_at IS NULL"
	if a.Admin {
		stmt += " AND role='admin'"
	}
	return one[bool](q.row(ctx, "SELECT EXISTS("+stmt+")", a.Actor))
}
func (q *Queries) KbLockImageImport(ctx context.Context, key string) (bool, error) {
	if q.flavor == sb.PostgreSQL {
		return one[bool](q.row(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($0::text,0))", key))
	}
	if err := q.apply(ctx, "INSERT INTO kb_mutex(name) VALUES($0) ON DUPLICATE KEY UPDATE name=name", key); err != nil {
		return false, err
	}
	return one[bool](q.row(ctx, "SELECT TRUE FROM kb_mutex WHERE name=$0 FOR UPDATE NOWAIT", key))
}
func (q *Queries) ResolveKbImportTag(ctx context.Context, a kb.ImportTag) (string, error) {
	if q.flavor == sb.PostgreSQL {
		return one[string](q.row(ctx, `INSERT INTO tags(name,created_by_user_id) VALUES($0,$1) ON CONFLICT (lower(name)) WHERE deleted_at IS NULL DO UPDATE SET name=tags.name RETURNING id::text`, a.Name, a.CreatedByUserID))
	}
	if err := q.apply(ctx, "INSERT INTO tags(name,created_by_user_id) VALUES($0,$1) ON DUPLICATE KEY UPDATE name=name", a.Name, a.CreatedByUserID); err != nil {
		return "", err
	}
	return one[string](q.row(ctx, "SELECT id FROM tags WHERE LOWER(name)=LOWER($0) AND deleted_at IS NULL FOR UPDATE", a.Name))
}
