package query

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	kb "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
	"strings"
)

// 只使用 ASCII 字母与数字，避开布尔语法、停用词和 InnoDB 短词截断。
func mysqlTokens(terms []string) string {
	words := make([]string, 0, len(terms))
	for _, term := range terms {
		if term != "" {
			h := sha256.Sum256([]byte(term))
			words = append(words, "kb"+hex.EncodeToString(h[:]))
		}
	}
	return strings.Join(words, " ")
}
func (q reads) TextHits(ctx context.Context, a kb.TextQuery) ([]kb.Hit, error) {
	if a.KBID == "" || len(a.Terms) == 0 || a.Limit <= 0 {
		return nil, errors.New("缺少全文检索范围或词项")
	}
	b := q.flavor.NewSelectBuilder()
	var score, match string
	if q.flavor == sb.MySQL {
		tokens := mysqlTokens(a.Terms)
		if tokens == "" {
			return nil, errors.New("缺少检索词")
		}
		score = "MATCH(c.search_tokens) AGAINST (" + b.Var(tokens) + " IN BOOLEAN MODE)"
		match = score
	} else {
		ts := "to_tsquery('simple'," + b.Var(strings.Join(a.Terms, " | ")) + ")"
		score = "ts_rank_cd(c.search_tsv," + ts + ")"
		match = "c.search_tsv @@ " + ts
	}
	b.Select("c.id", score+" AS relevance").From("knowledge_base_chunks c").Join("knowledge_base_documents d", "d.id=c.document_id AND d.kb_id=c.kb_id")
	b.Where(b.Equal("c.kb_id", a.KBID), match)
	if len(a.FileTypes) > 0 {
		b.Where(b.In("d.file_type", sb.Flatten(a.FileTypes)...))
	}
	b.OrderBy("relevance DESC", "c.chunk_index", "c.id").Limit(min(50, a.Limit))
	return q.hits(ctx, a.KBID, b)
}
func (q reads) LocalHits(ctx context.Context, book, model, vector string, types []string, limit int) ([]kb.Hit, error) {
	if q.external || q.flavor != sb.PostgreSQL || book == "" || model == "" || limit <= 0 {
		return nil, errors.New("缺少有效的同库向量范围")
	}
	b := q.flavor.NewSelectBuilder()
	distance := "c.embedding <=> " + b.Var(vector) + "::text::vector"
	b.Select("c.id", "1-("+distance+") AS relevance").From("knowledge_base_chunks c").Join("knowledge_base_documents d", "d.id=c.document_id AND d.kb_id=c.kb_id").Join("knowledge_bases k", "k.id=c.kb_id AND k.embedding_model_id=c.embedding_model_id AND k.embedding_dimension=vector_dims(c.embedding)")
	b.Where(b.Equal("c.kb_id", book), b.Equal("c.embedding_model_id", model), b.IsNotNull("c.embedding"))
	if len(types) > 0 {
		b.Where(b.In("d.file_type", sb.Flatten(types)...))
	}
	b.OrderBy(distance, "c.chunk_index", "c.id").Limit(min(limit, 50))
	hits, err := q.hits(ctx, book, b)
	for i := range hits {
		hits[i].ModelID = model
	}
	return hits, err
}
func (q reads) hits(ctx context.Context, id string, b *sb.SelectBuilder) ([]kb.Hit, error) {
	stmt, args := b.Build()
	out := []kb.Hit{}
	err := q.scanRows(ctx, stmt, args, func(row storage.Row) error {
		h := kb.Hit{KBID: id}
		if err := row.Scan(&h.ChunkID, &h.Score); err != nil {
			return err
		}
		h.Version = h.ChunkID
		out = append(out, h)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// 整篇重切先删除旧分片再插入，分片 UUID 是已发布正文的不可复用标识。
func (q reads) ResolveHits(ctx context.Context, id string, hits []kb.Hit, types []string) ([]map[string]any, error) {
	if id == "" || len(hits) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(hits))
	for _, h := range hits {
		if h.KBID == id && h.ChunkID != "" && h.Version == h.ChunkID {
			ids = append(ids, h.ChunkID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	b := q.flavor.NewSelectBuilder().Select("c.id", "c.document_id", "c.chunk_index", "c.content", "d.title", "d.file_type", "d.storage_key IS NOT NULL AND d.storage_key<>''", "c.heading_path", "c.page_no", "c.source_url").From("knowledge_base_chunks c").Join("knowledge_base_documents d", "d.id=c.document_id AND d.kb_id=c.kb_id")
	if !q.external && q.flavor == sb.PostgreSQL && hits[0].ModelID != "" {
		b.Join("knowledge_bases k", "k.id=c.kb_id AND k.embedding_model_id=c.embedding_model_id AND k.embedding_dimension=vector_dims(c.embedding)").Join("models m", "m.id=k.embedding_model_id AND m.enabled AND m.deleted_at IS NULL").Where(b.Equal("c.embedding_model_id", hits[0].ModelID))
	}
	if q.external {
		b.SelectMore("p.point_id", "p.generation", "p.model_id").Join("knowledge_bases k", "k.id=c.kb_id").JoinWithOption(sb.LeftJoin, "kb_vector_points p", "p.chunk_id=c.id AND p.content_version=c.id AND p.kb_id=c.kb_id AND p.model_id=k.embedding_model_id AND p.dimension=k.embedding_dimension AND p.ready AND p.document_id=c.document_id AND EXISTS(SELECT 1 FROM kb_vector_scopes v JOIN models m ON m.id=v.model_id AND m.enabled AND m.deleted_at IS NULL WHERE v.kb_id=p.kb_id AND v.generation=p.generation AND v.dimension=p.dimension AND v.model_id=p.model_id AND m.kind='embedding' AND m.ownership_type='system' AND "+q.dimension("m.")+"=v.dimension)")
	}
	b.Where(b.Equal("c.kb_id", id), b.In("c.id", sb.Flatten(ids)...))
	if len(types) > 0 {
		b.Where(b.In("d.file_type", sb.Flatten(types)...))
	}
	stmt, args := b.Build()
	items := map[string]map[string]any{}
	points := map[string]kb.Hit{}
	err := q.scanRows(ctx, stmt, args, func(row storage.Row) error {
		var chunk, doc, content, title string
		var idx int32
		var file, heading, url, point, gen, model *string
		var page *int32
		var original bool
		dst := []any{&chunk, &doc, &idx, &content, &title, &file, &original, &heading, &page, &url}
		if q.external {
			dst = append(dst, &point, &gen, &model)
		}
		if err := row.Scan(dst...); err != nil {
			return err
		}
		if point != nil && gen != nil && model != nil {
			points[chunk] = kb.Hit{PointID: *point, Generation: *gen, ModelID: *model}
		}
		items[chunk] = map[string]any{"kb_id": id, "document_id": doc, "chunk_id": chunk, "chunk_index": float64(idx), "content": content, "title": title, "file_type": nullable(file), "has_original": original, "heading_path": nullable(heading), "page_no": nullable(page), "source_url": nullable(url)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for _, h := range hits {
		v := items[h.ChunkID]
		if v == nil || h.KBID != id || h.Version != h.ChunkID {
			continue
		}
		if h.PointID != "" {
			p := points[h.ChunkID]
			if p.PointID != h.PointID || p.Generation != h.Generation || p.ModelID != h.ModelID {
				continue
			}
		}
		v["score"] = h.Score
		out = append(out, v)
		delete(items, h.ChunkID)
	}
	return out, nil
}
