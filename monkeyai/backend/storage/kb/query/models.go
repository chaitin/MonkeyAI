package query

import (
	"context"
	"encoding/json"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	kb "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
	"strings"
)

func (q reads) dimension(alias string) string {
	if q.flavor == sb.MySQL {
		return "CAST(JSON_UNQUOTE(JSON_EXTRACT(" + alias + "embedding_config,'$.dimension')) AS SIGNED)"
	}
	return "(" + alias + "embedding_config->>'dimension')::integer"
}

const liveModel = "kind='embedding' AND ownership_type='system' AND enabled AND deleted_at IS NULL"

func (q reads) GetEmbeddingModel(ctx context.Context, id string) (int64, error) {
	return one[int64](q.row(ctx, "SELECT COALESCE("+q.dimension("")+",0) FROM models WHERE id=$0 AND "+liveModel, id))
}
func (q reads) SelectKbEmbeddingModel(ctx context.Context, preferred string) (kb.ModelChoice, error) {
	dim := q.dimension("")
	var out kb.ModelChoice
	err := q.row(ctx, "SELECT id,"+dim+" FROM models WHERE "+liveModel+" AND "+dim+">0 ORDER BY ("+q.idText("id")+"=$0) DESC,created_at,id LIMIT 1", preferred).Scan(&out.ID, &out.Dimension)
	return out, err
}
func (q *Queries) GetKbEmbedding(ctx context.Context, id string) (kb.Binding, error) {
	var v kb.Binding
	err := q.row(ctx, "SELECT embedding_model_id,embedding_dimension FROM knowledge_bases WHERE id=$0 AND enabled FOR SHARE", id).Scan(&v.EmbeddingModelID, &v.EmbeddingDimension)
	return v, err
}
func (q *Queries) SetKbEmbeddingModel(ctx context.Context, a kb.ModelBinding) error {
	var model *string
	if a.EmbeddingModelID != "" {
		model = &a.EmbeddingModelID
	}
	return q.UpdateResource(ctx, &a.ID, kb.ResourcePatch{EmbeddingModelID: kb.ResourceField[string]{Set: true, Value: model}, EmbeddingDimension: kb.ResourceField[int32]{Set: true, Value: a.EmbeddingDimension}})
}
func (q reads) ListKbEmbeddingSyncCandidates(ctx context.Context) ([]string, error) {
	dim := q.dimension("m.")
	return collect(ctx, q, scalar[string], `SELECT k.id FROM knowledge_bases k LEFT JOIN models m ON m.id=k.embedding_model_id AND m.kind='embedding' AND m.ownership_type='system' AND m.enabled AND m.deleted_at IS NULL AND `+dim+`>0 WHERE k.enabled AND ((k.embedding_model_id IS NULL AND EXISTS(SELECT 1 FROM models WHERE `+liveModel+` AND `+q.dimension("")+`>0)) OR (k.embedding_model_id IS NOT NULL AND ((m.id IS NULL AND k.embedding_dimension IS NOT NULL) OR (m.id IS NOT NULL AND (k.embedding_dimension IS NULL OR k.embedding_dimension<>`+dim+`))))) ORDER BY k.created_at,k.id`)
}
func (q reads) ListKnowledgeModelAffectedBases(ctx context.Context, id string) ([]string, error) {
	return collect(ctx, q, scalar[string], "SELECT id FROM knowledge_bases WHERE embedding_model_id=$0 OR embedding_model_id IS NULL ORDER BY id", id)
}
func (q reads) GetKnowledgeConcurrency(ctx context.Context) ([]byte, error) {
	if q.flavor == sb.MySQL {
		return one[[]byte](q.row(ctx, "SELECT value FROM settings WHERE `key`='kb_concurrency'"))
	}
	return one[[]byte](q.row(ctx, "SELECT value FROM settings WHERE key='kb_concurrency'"))
}
func (q *Queries) SaveKnowledgeConcurrency(ctx context.Context, a kb.Concurrency) error {
	stmt := "INSERT INTO settings(key,value,schema_version,updated_by_user_id) VALUES('kb_concurrency',$0,1,$1) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_by_user_id=EXCLUDED.updated_by_user_id,updated_at=CURRENT_TIMESTAMP"
	if q.flavor == sb.MySQL {
		stmt = "INSERT INTO settings(`key`,value,schema_version,updated_by_user_id) VALUES('kb_concurrency',$0,1,$1) AS incoming ON DUPLICATE KEY UPDATE value=incoming.value,updated_by_user_id=incoming.updated_by_user_id,updated_at=CURRENT_TIMESTAMP"
	}
	return q.apply(ctx, stmt, string(a.Value), a.Actor)
}
func (q *Queries) LockKnowledgeModel(ctx context.Context, kind string) error {
	if q.flavor == sb.PostgreSQL {
		return q.apply(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('knowledge-model:' || $0::text,0))", kind)
	}
	return q.apply(ctx, "INSERT INTO kb_mutex(name) VALUES($0) ON DUPLICATE KEY UPDATE name=name", "model:"+kind)
}

const embedded = " FROM models WHERE kind='embedding' AND ownership_type='system' AND deleted_at IS NULL"

func (q reads) modelSQL(filter bool) string {
	cols := "id,kind,model_id,base_url,api_key,protocol,proxy_id,advanced_config,enabled,created_at,updated_at"
	a := "SELECT " + cols + ",NULL AS embedding_config FROM knowledge_base_models"
	b := "SELECT " + cols + ",embedding_config" + embedded
	if filter {
		a += " WHERE kind=$0"
		b += " AND $0='embedding'"
	}
	return a + " UNION ALL (" + b + " ORDER BY created_at DESC,id DESC LIMIT 1)"
}
func scanModel(r storage.Row, b *[]byte) error {
	var id, kind, model, url, key, protocol string
	var proxy *string
	var cfg, embedding []byte
	var enabled bool
	var created, updated any
	if err := r.Scan(&id, &kind, &model, &url, &key, &protocol, &proxy, &cfg, &enabled, &created, &updated, &embedding); err != nil {
		return err
	}
	out := map[string]any{"id": id, "kind": kind, "model_id": model, "base_url": url, "api_key": key, "protocol": protocol, "proxy_id": proxy, "advanced_config": json.RawMessage(cfg), "enabled": enabled, "created_at": created, "updated_at": updated}
	if len(embedding) > 0 {
		out["embedding_config"] = json.RawMessage(embedding)
	}
	var err error
	*b, err = json.Marshal(out)
	return err
}
func (q reads) ListKnowledgeModels(ctx context.Context) ([][]byte, error) {
	return collect(ctx, q, scanModel, q.modelSQL(false))
}
func (q reads) GetKnowledgeModel(ctx context.Context, kind string) ([]byte, error) {
	var out []byte
	err := scanModel(q.row(ctx, q.modelSQL(true), kind), &out)
	return out, err
}
func (q *Queries) SaveKnowledgeModel(ctx context.Context, data []byte) ([]byte, error) {
	return q.saveModel(ctx, data, false)
}
func (q *Queries) SaveKnowledgeEmbeddingModel(ctx context.Context, data []byte) ([]byte, error) {
	return q.saveModel(ctx, data, true)
}
func (q *Queries) saveModel(ctx context.Context, data []byte, embedding bool) ([]byte, error) {
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	table, conflict := "knowledge_base_models", "kind"
	cols := []string{"id", "kind", "model_id", "base_url", "api_key", "protocol", "proxy_id", "advanced_config", "enabled"}
	if embedding {
		table, conflict = "models", "id"
		cols = append(cols, "owner_user_id", "ownership_type", "display_name", "embedding_config")
		m["kind"] = "embedding"
		m["display_name"] = m["model_id"]
		m["ownership_type"] = "system"
		m["protocol"] = "openai_embeddings"
		m["advanced_config"] = map[string]any{}
	}
	args := make([]any, len(cols))
	var assignments []string
	for i, col := range cols {
		v := m[col]
		if col == "embedding_config" || col == "advanced_config" {
			raw, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			v = string(raw)
		}
		args[i] = v
		if col == conflict || embedding && (col == "owner_user_id" || col == "ownership_type" || col == "protocol" || col == "kind" || col == "advanced_config") {
			continue
		}
		if q.flavor == sb.PostgreSQL {
			assignments = append(assignments, col+"=EXCLUDED."+col)
		} else {
			assignments = append(assignments, col+"=incoming."+col)
		}
	}
	assignments = append(assignments, "updated_at=CURRENT_TIMESTAMP")
	b := q.flavor.NewInsertBuilder().InsertInto(table).Cols(cols...).Values(args...)
	suffix := "ON CONFLICT(" + conflict + ") DO UPDATE SET "
	if q.flavor == sb.MySQL {
		suffix = "AS incoming ON DUPLICATE KEY UPDATE "
	}
	stmt, values := b.SQL(suffix + strings.Join(assignments, ",")).Build()
	if _, err := q.exec.Exec(ctx, stmt, values...); err != nil {
		return nil, err
	}
	return q.GetKnowledgeModel(ctx, m["kind"].(string))
}
