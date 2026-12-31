package query

import (
	"errors"
	"reflect"
	"regexp"
	"testing"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

func TestResourceWrites(t *testing.T) {
	const id, actor, name = "库'?$1", "作者'$2", "名称'_%?"
	const config = `{"type":"weighted_rrf","extra":"'?$1"}`
	const insert = "INSERT INTO knowledge_bases (id, owner_user_id, created_by_user_id, ownership_type, name, description, enabled, embedding_model_id, embedding_dimension, fusion_config) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)"
	const update = "UPDATE knowledge_bases SET revision = revision + 1, updated_at = CURRENT_TIMESTAMP"
	placeholders := regexp.MustCompile(`\$[0-9]+`)
	for _, flavor := range []sb.Flavor{sb.PostgreSQL, sb.MySQL} {
		t.Run(flavor.String(), func(t *testing.T) {
			ctx := t.Context()
			db := &documentDB{err: errors.New("执行失败")}
			q := New(db, flavor)
			check := func(err error, want string, args ...any) {
				t.Helper()
				if flavor == sb.MySQL {
					want = placeholders.ReplaceAllString(want, "?")
				}
				if err != db.err || db.calls != 1 || db.ctx != ctx || db.stmt != want || !reflect.DeepEqual(db.args, args) {
					t.Fatalf("写入的参数、执行次数或原始错误不符：%s，参数数 %d，错误 %v", db.stmt, len(db.args), err)
				}
				db.calls = 0
			}
			in := kbstore.ResourceCreate{
				ID: new(id), ActorID: new(actor), OwnershipType: "user", Name: new(name), Description: new(""),
				Enabled: new(false), EmbeddingModelID: new("模型"), EmbeddingDimension: new(int32(3)), FusionConfig: []byte(config),
			}
			check(q.CreateResource(ctx, in), insert, id, actor, actor, "user", name, "", false, "模型", int32(3), config)
			in.EmbeddingModelID, in.EmbeddingDimension = nil, nil
			check(q.CreateResource(ctx, in), insert, id, actor, actor, "user", name, "", false, nil, nil, config)
			patch := kbstore.ResourcePatch{Name: kbstore.ResourceField[string]{Set: true, Value: new(name)}}
			check(q.UpdateResource(ctx, in.ID, patch), update+", name = $1 WHERE id = $2", name, id)
			patch = kbstore.ResourcePatch{
				Description:        kbstore.ResourceField[string]{Set: true, Value: new("")},
				Enabled:            kbstore.ResourceField[bool]{Set: true, Value: new(false)},
				EmbeddingModelID:   kbstore.ResourceField[string]{Set: true},
				EmbeddingDimension: kbstore.ResourceField[int32]{Set: true},
				FusionConfig:       []byte(config),
			}
			check(q.UpdateResource(ctx, in.ID, patch), update+", description = $1, enabled = $2, embedding_model_id = $3, embedding_dimension = $4, fusion_config = $5 WHERE id = $6", "", false, nil, nil, config, id)
			check(q.UpdateResource(ctx, in.ID, kbstore.ResourcePatch{}), update+" WHERE id = $1", id)
			check(q.TouchResource(ctx, id), update+" WHERE id = $1", id)
			check(q.SetEnabled(ctx, in.ID, new(false)), update+", enabled = $1 WHERE id = $2", false, id)
			check(q.SetEnabled(ctx, nil, nil), update+", enabled = $1 WHERE id = $2", nil, nil)
			check(q.DeleteResource(ctx, id), "DELETE FROM knowledge_bases WHERE id = $1", id)
		})
	}
}
