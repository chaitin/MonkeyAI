package query

import (
	"context"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

type reader struct {
	q           Reads
	kbID, docID string
}

func (q Reads) Reader(kbID, docID string) kbstore.Reader {
	return reader{q: q, kbID: kbID, docID: docID}
}

func (r reader) Document(ctx context.Context) (kbstore.Document, error) {
	return r.document(ctx, false)
}

func (q *Queries) LockDocument(ctx context.Context, kbID, docID string) (kbstore.Document, error) {
	return (reader{q: q.Reads, kbID: kbID, docID: docID}).document(ctx, true)
}

func (q Reads) documentRow(ctx context.Context, kbID, id string, lock bool, columns ...string) Row {
	b := q.flavor.NewSelectBuilder()
	b.Select(columns...).From("knowledge_base_documents")
	b.Where(b.Equal("kb_id", kbID), b.Equal("id", id))
	if lock {
		b.ForUpdate()
	}
	stmt, args := b.Build()
	return q.db.QueryRow(ctx, stmt, args...)
}

func (r reader) document(ctx context.Context, lock bool) (kbstore.Document, error) {
	row := r.q.documentRow(ctx, r.kbID, r.docID, lock,
		"id", "kb_id", "parent_id", "node_type", "position", "title", "source_type", "content",
		"file_name", "mime_type", "file_type", "size_bytes", "status", "error_message", "chunk_count", "revision",
		"learned_at", "created_at", "updated_at", "updated_by_user_id", "content_updated_at", "storage_key")
	var d kbstore.Document
	var storageKey *string
	err := row.Scan(&d.ID, &d.KBID, &d.ParentID, &d.NodeType, &d.Position,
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
	var revision int32
	err := q.documentRow(ctx, kbID, docID, false, "revision").Scan(&revision)
	return revision, err
}

// DocumentKB 只解析归属；正文、原件与行锁必须另按父库和文档共同限定。
func (q Reads) DocumentKB(ctx context.Context, id string) (string, error) {
	b := q.flavor.NewSelectBuilder()
	b.Select("kb_id").From("knowledge_base_documents").Where(b.Equal("id", id))
	stmt, args := b.Build()
	var kbID string
	err := q.db.QueryRow(ctx, stmt, args...).Scan(&kbID)
	return kbID, err
}

type Node struct {
	NodeType string
	ParentID *string
	Position float64
}

func (q Reads) DocumentNode(ctx context.Context, kbID, id string) (Node, error) {
	var n Node
	err := q.documentRow(ctx, kbID, id, false, "node_type", "parent_id", "position").Scan(&n.NodeType, &n.ParentID, &n.Position)
	return n, err
}

type Original struct {
	ID, KBID, NodeType   string
	FileType, StorageKey *string
}

func (q Reads) DocumentOriginal(ctx context.Context, kbID, id string) (Original, error) {
	var o Original
	err := q.documentRow(ctx, kbID, id, false, "id", "kb_id", "node_type", "file_type", "storage_key").
		Scan(&o.ID, &o.KBID, &o.NodeType, &o.FileType, &o.StorageKey)
	return o, err
}

type ImportSource struct {
	CreatedBy  string
	StorageKey *string
}

func (q Reads) ImportSource(ctx context.Context, kbID, id string) (ImportSource, error) {
	var src ImportSource
	err := q.documentRow(ctx, kbID, id, false, "created_by_user_id", "storage_key").Scan(&src.CreatedBy, &src.StorageKey)
	return src, err
}

type DocumentState struct {
	ID, KBID, NodeType, Status string
	Revision, ChunkCount       int32
}

func (q *Queries) LockDocumentState(ctx context.Context, kbID, id string) (DocumentState, error) {
	var s DocumentState
	err := q.documentRow(ctx, kbID, id, true, "id", "kb_id", "node_type", "status", "revision", "chunk_count").
		Scan(&s.ID, &s.KBID, &s.NodeType, &s.Status, &s.Revision, &s.ChunkCount)
	return s, err
}

type LearningSource struct {
	ID, KBID, NodeType, Content, CreatedBy string
	Revision                               int32
	FileType                               *string
}

func (q *Queries) LockLearningSource(ctx context.Context, kbID, id string) (LearningSource, error) {
	var s LearningSource
	err := q.documentRow(ctx, kbID, id, true, "id", "kb_id", "node_type", "revision", "file_type", "content", "created_by_user_id").
		Scan(&s.ID, &s.KBID, &s.NodeType, &s.Revision, &s.FileType, &s.Content, &s.CreatedBy)
	return s, err
}
