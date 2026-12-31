package query

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	kb "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
	"strings"
	"time"
)

func (q *Queries) DeleteKbChunksByKb(ctx context.Context, id string) error {
	if q.external {
		if err := q.Retire(ctx, id, ""); err != nil {
			return err
		}
	}
	return q.apply(ctx, "DELETE FROM knowledge_base_chunks WHERE kb_id=$0", id)
}
func (q *Queries) DeleteKbChunksByDocument(ctx context.Context, id string) error {
	if q.external {
		if err := q.ClearDocumentVectors(ctx, id); err != nil {
			return err
		}
	}
	return q.apply(ctx, "DELETE FROM knowledge_base_chunks WHERE document_id=$0", id)
}
func (q *Queries) ClearKbVectors(ctx context.Context, id string) error {
	return q.clearVectors(ctx, "kb_id", id)
}
func (q *Queries) ClearDocumentVectors(ctx context.Context, id string) error {
	return q.clearVectors(ctx, "document_id", id)
}
func (q *Queries) clearVectors(ctx context.Context, col, id string) error {
	if q.external {
		if col == "kb_id" {
			return q.Retire(ctx, id, "")
		}
		book, err := q.DocumentKB(ctx, id)
		if err != nil {
			return err
		}
		return q.Retire(ctx, book, id)
	}
	if q.flavor == sb.MySQL {
		return nil
	}
	return q.apply(ctx, "UPDATE knowledge_base_chunks SET embedding=NULL,embedding_model_id=NULL,metadata=metadata-'vector_error',updated_at=CURRENT_TIMESTAMP WHERE "+col+"=$0", id)
}
func (q reads) ListKbChunksForRebuild(ctx context.Context, id string) ([]kb.ChunkText, error) {
	return collect(ctx, q, func(r storage.Row, v *kb.ChunkText) error {
		return r.Scan(&v.ID, &v.DocumentID, &v.Content, &v.FileType)
	}, `SELECT c.id,c.document_id,c.content,COALESCE(d.file_type,'') FROM knowledge_base_chunks c JOIN knowledge_base_documents d ON d.id=c.document_id AND d.kb_id=c.kb_id WHERE c.kb_id=$0 ORDER BY c.document_id,c.chunk_index`, id)
}
func (q reads) ListKbChunksNeedingVector(ctx context.Context, a kb.MissingVectors) ([]kb.ChunkText, error) {
	if q.flavor == sb.MySQL || q.external {
		return nil, errors.New("当前索引不支持同库向量补建")
	}
	return collect(ctx, q, func(r storage.Row, v *kb.ChunkText) error { return r.Scan(&v.ID, &v.DocumentID, &v.Content) }, `SELECT c.id,c.document_id,c.content FROM knowledge_base_chunks c JOIN knowledge_base_documents d ON d.id=c.document_id AND d.kb_id=c.kb_id WHERE c.kb_id=$0 AND c.document_id=$1 AND (c.embedding IS NULL OR c.embedding_model_id IS DISTINCT FROM $2::uuid) ORDER BY c.chunk_index,c.id`, a.KbID, a.DocumentID, a.EmbeddingModelID)
}
func (q *Queries) UpdateKbChunkVector(ctx context.Context, a kb.VectorUpdate) error {
	if q.flavor != sb.PostgreSQL || q.external {
		return errors.New("当前组合不允许写入同库向量")
	}
	return q.apply(ctx, `UPDATE knowledge_base_chunks SET embedding=$0::text::vector,embedding_model_id=$1,metadata=$2::text::jsonb,updated_at=CURRENT_TIMESTAMP WHERE id=$3`, a.Embedding, a.EmbeddingModelID, a.Metadata, a.ID)
}
func (q *Queries) UpdateKbChunkLexical(ctx context.Context, a kb.LexicalUpdate) error {
	tokens := a.SearchTokens
	set := "search_tokens=$0,search_tsv=to_tsvector('simple',$0::text)"
	if q.flavor == sb.MySQL {
		tokens = mysqlTokens(strings.Fields(tokens))
		set = "search_tokens=$0"
	}
	return q.apply(ctx, "UPDATE knowledge_base_chunks SET "+set+",updated_at=CURRENT_TIMESTAMP WHERE id=$1", tokens, a.ID)
}
func (q *Queries) InsertKbChunk(ctx context.Context, a kb.ChunkInput) error {
	cols := "kb_id,document_id,chunk_index,content,token_count,search_tokens,metadata,heading_path,page_no,source_url"
	values := "$0,$1,$2,$3,$4,$5,$6,$7,$8,$9"
	if q.flavor == sb.MySQL {
		a.SearchTokens = mysqlTokens(strings.Fields(a.SearchTokens))
	}
	args := []any{a.KbID, a.DocumentID, a.ChunkIndex, a.Content, a.TokenCount, a.SearchTokens, a.Metadata, a.HeadingPath, a.PageNo, a.SourceUrl}
	if q.flavor == sb.PostgreSQL {
		cols += ",search_tsv"
		values += ",to_tsvector('simple',$5::text)"
		if !q.external {
			cols += ",embedding,embedding_model_id"
			values += ",$10::text::vector,$11"
			args = append(args, a.Embedding, a.EmbeddingModelID)
		}
	}
	stmt := "INSERT INTO knowledge_base_chunks (" + cols + ") VALUES (" + values + ") "
	if q.external {
		return q.apply(ctx, stmt, args...)
	}
	alias := "EXCLUDED"
	if q.flavor == sb.PostgreSQL {
		stmt += "ON CONFLICT (kb_id,document_id,chunk_index) DO UPDATE SET "
	} else {
		alias = "incoming"
		stmt += "AS incoming ON DUPLICATE KEY UPDATE "
	}
	for _, col := range strings.Split(cols, ",")[3:] {
		stmt += col + "=" + alias + "." + col + ","
	}
	return q.apply(ctx, stmt+"updated_at=CURRENT_TIMESTAMP", args...)
}
func (q reads) ListKbChunks(ctx context.Context, id string) ([][]byte, error) {
	vector := "c.embedding IS NOT NULL,c.embedding_model_id"
	join := ""
	if q.flavor == sb.MySQL {
		vector = "FALSE,NULL"
	}
	if q.external {
		vector = "p.point_id IS NOT NULL,p.model_id"
		join = " LEFT JOIN kb_vector_points p ON p.chunk_id=c.id AND p.kb_id=c.kb_id AND p.ready AND p.content_version=c.id AND p.document_id=c.document_id AND EXISTS(SELECT 1 FROM kb_vector_scopes v JOIN models m ON m.id=v.model_id AND m.enabled AND m.deleted_at IS NULL WHERE v.kb_id=p.kb_id AND v.generation=p.generation AND v.dimension=p.dimension AND v.model_id=p.model_id AND " + q.dimension("m.") + "=v.dimension) JOIN knowledge_bases k ON k.id=c.kb_id"
		vector = "COALESCE(p.model_id=k.embedding_model_id AND p.dimension=k.embedding_dimension,FALSE),CASE WHEN p.model_id=k.embedding_model_id AND p.dimension=k.embedding_dimension THEN p.model_id END"
	}
	return collect(ctx, q, func(row storage.Row, dst *[]byte) error {
		var chunk, doc, book, content string
		var index int32
		var count, page *int32
		var has bool
		var model, heading, url *string
		var created, updated time.Time
		if err := row.Scan(&chunk, &doc, &book, &index, &content, &count, &has, &model, &heading, &page, &url, &created, &updated); err != nil {
			return err
		}
		var err error
		*dst, err = json.Marshal(map[string]any{"chunk_id": chunk, "document_id": doc, "kb_id": book, "chunk_index": index, "content": content, "token_count": count, "has_vector": has, "embedding_model_id": model, "heading_path": heading, "page_no": page, "source_url": url, "created_at": created, "updated_at": updated})
		return err
	}, "SELECT c.id,c.document_id,c.kb_id,c.chunk_index,c.content,c.token_count,"+vector+",c.heading_path,c.page_no,c.source_url,c.created_at,c.updated_at FROM knowledge_base_chunks c"+join+" WHERE c.document_id=$0 ORDER BY c.chunk_index", id)
}
