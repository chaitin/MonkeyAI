package query

import (
	"context"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

type Writer struct {
	q           *Queries
	kbID, docID string
	revision    int32
}

func (w Writer) CancelLearning(ctx context.Context) error {
	return w.q.CancelKbLearningJobsByDocument(ctx, &w.docID)
}
func (w Writer) DeleteChunks(ctx context.Context) error {
	return w.q.DeleteKbChunksByDocument(ctx, w.docID)
}
func (w Writer) EnqueueLearning(ctx context.Context) error {
	var binding kbstore.Binding
	if w.q.external || w.q.flavor == sb.PostgreSQL {
		var err error
		binding, err = w.q.GetKbEmbedding(ctx, w.kbID)
		if err != nil {
			return err
		}
	}
	rev := w.revision + 1
	params := kbstore.Enqueue{KbID: w.kbID, DocumentID: &w.docID, Operation: "relearn", DocumentRevision: &rev}
	if binding.EmbeddingModelID != nil && binding.EmbeddingDimension != nil && *binding.EmbeddingDimension > 0 {
		params.EmbeddingModelID, params.EmbeddingDimension = binding.EmbeddingModelID, binding.EmbeddingDimension
	}
	return w.q.CreateKbLearningJob(ctx, params)
}

func (q *Queries) Writer(kbID, docID string, revision int32) Writer {
	return Writer{q, kbID, docID, revision}
}

func (w Writer) UpdateBody(ctx context.Context, m kbstore.Metadata, body string) (int64, error) {
	m.SizeBytes = int64(len(body))
	return w.update(ctx, m, &body)
}

func (w Writer) UpdateMetadata(ctx context.Context, m kbstore.Metadata) (int64, error) {
	return w.update(ctx, m, nil)
}

func (w Writer) update(ctx context.Context, m kbstore.Metadata, body *string) (int64, error) {
	b := w.q.flavor.NewUpdateBuilder().Update("knowledge_base_documents")
	b.Set(b.Assign("title", m.Title), b.Assign("source_type", m.SourceType), b.Assign("size_bytes", m.SizeBytes),
		b.Incr("revision"), b.Assign("updated_at", sb.Raw("CURRENT_TIMESTAMP")))
	if m.FileName != nil {
		b.SetMore(b.Assign("file_name", *m.FileName))
	}
	if m.MimeType != nil {
		b.SetMore(b.Assign("mime_type", *m.MimeType))
	}
	if body != nil {
		b.SetMore(b.Assign("content", *body), "status = 'pending'", "error_message = NULL", "chunk_count = 0", "learned_at = NULL")
	}
	b.Where(b.Equal("kb_id", w.kbID), b.Equal("id", w.docID), b.Equal("revision", w.revision))
	stmt, args := b.Build()
	return w.q.exec.Exec(ctx, stmt, args...)
}
