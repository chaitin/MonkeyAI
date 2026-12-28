package query

import (
	"context"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

type reader struct {
	q           *Queries
	kbID, docID string
}

func (q *Queries) Reader(kbID, docID string) kbstore.Reader {
	return reader{q: q, kbID: kbID, docID: docID}
}

func (r reader) Document(ctx context.Context) (kbstore.Document, error) {
	b := r.q.flavor.NewSelectBuilder()
	b.Select("id", "kb_id", "parent_id", "node_type", "position", "title", "source_type", "content",
		"file_name", "mime_type", "file_type", "size_bytes", "status", "error_message", "chunk_count", "revision",
		"learned_at", "created_at", "updated_at", "updated_by_user_id", "content_updated_at", "storage_key").
		From("knowledge_base_documents")
	b.Where(b.Equal("kb_id", r.kbID), b.Equal("id", r.docID))
	stmt, args := b.Build()
	var d kbstore.Document
	var storageKey *string
	err := r.q.db.QueryRow(ctx, stmt, args...).Scan(&d.ID, &d.KBID, &d.ParentID, &d.NodeType, &d.Position,
		&d.Title, &d.SourceType, &d.Content, &d.FileName, &d.MimeType, &d.FileType, &d.SizeBytes, &d.Status,
		&d.ErrorMessage, &d.ChunkCount, &d.Revision, &d.LearnedAt, &d.CreatedAt, &d.UpdatedAt, &d.UpdatedByUserID,
		&d.ContentUpdatedAt, &storageKey)
	if err != nil {
		return kbstore.Document{}, err
	}
	d.HasOriginal = storageKey != nil && *storageKey != ""
	return d, nil
}

func (q *Queries) DocumentRevision(ctx context.Context, kbID, docID string) (int32, error) {
	b := q.flavor.NewSelectBuilder()
	b.Select("revision").From("knowledge_base_documents")
	b.Where(b.Equal("kb_id", kbID), b.Equal("id", docID))
	stmt, args := b.Build()
	var revision int32
	err := q.db.QueryRow(ctx, stmt, args...).Scan(&revision)
	return revision, err
}
