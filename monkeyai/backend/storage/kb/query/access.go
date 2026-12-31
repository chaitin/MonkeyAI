package query

import (
	"context"
	"slices"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

func (q reads) KnowledgeBases(ctx context.Context, ids []string) ([]kbstore.KnowledgeBase, error) {
	b := q.flavor.NewSelectBuilder().Select(accessColumns).From("knowledge_bases")
	var books []kbstore.KnowledgeBase
	err := q.accessRows(ctx, b, "id", ids, func(row storage.Row) error {
		var k kbstore.KnowledgeBase
		if err := row.Scan(&k.ID, &k.OwnershipType, &k.OwnerUserID, &k.Enabled); err != nil {
			return err
		}
		books = append(books, k)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return books, nil
}

func (q reads) activeActor(actor string) *sb.SelectBuilder {
	b := q.flavor.NewSelectBuilder().From("users")
	return b.Where(b.Equal("id", actor), b.Equal("status", "active"), b.IsNull("deleted_at"))
}

func (q reads) ActorActive(ctx context.Context, actor string) (bool, error) {
	if actor == "" {
		return false, nil
	}
	stmt, args := q.activeActor(actor).Select("COUNT(*)").Build()
	var n int64
	err := q.db.QueryRow(ctx, stmt, args...).Scan(&n)
	return n > 0, err
}

func (q reads) ContentAccess(ctx context.Context, actor, id string) (int32, error) {
	levels, err := q.Grants(ctx, actor, []string{id})
	return levels[id], err
}

func (q reads) Grants(ctx context.Context, actor string, ids []string) (map[string]int32, error) {
	if actor == "" || len(ids) == 0 {
		return nil, nil
	}
	groups := q.flavor.Quote("groups")
	seed := q.flavor.NewSelectBuilder().Select("g.id", "g.parent_id").From(groups+" g").Join("group_users gu", "gu.group_id = g.id")
	seed.Where(seed.Equal("gu.user_id", actor), seed.IsNull("gu.removed_at"), seed.IsNull("g.deleted_at"))
	parent := q.flavor.NewSelectBuilder().Select("p.id", "p.parent_id").From(groups+" p").Join("user_groups ug", "ug.parent_id = p.id").Where("p.deleted_at IS NULL")
	ancestors := sb.WithRecursive(sb.CTEQuery("user_groups").As(sb.Union(seed, parent)))
	b := q.flavor.NewSelectBuilder().With(ancestors).Select("r.resource_id", "MAX(CASE WHEN r.access_level = 'read_write' THEN 2 ELSE 1 END)").From("effective_resource_grants r")
	b.Where(b.Equal("r.resource_type", "kb"), b.Exists(q.activeActor(actor).Select("1")),
		b.Or(b.Equal("r.user_id", actor), "r.all_users", b.In("r.group_id", q.flavor.NewSelectBuilder().Select("id").From("user_groups")))).GroupBy("r.resource_id")
	levels := make(map[string]int32, len(ids))
	err := q.accessRows(ctx, b, "r.resource_id", ids, func(row storage.Row) error {
		var id string
		var level int32
		if err := row.Scan(&id, &level); err != nil {
			return err
		}
		levels[id] = level
		return nil
	})
	if err != nil {
		return nil, err
	}
	return levels, nil
}

func (q reads) ExpertBindings(ctx context.Context, expert string, ids []string) (map[string]bool, error) {
	if expert == "" || len(ids) == 0 {
		return nil, nil
	}
	b := q.flavor.NewSelectBuilder().Select("kb_id").From("expert_knowledge_bases")
	// 与资源授权的 HasAccess 一致，待审批的创建不能成为委托来源。
	draft := q.flavor.NewSelectBuilder().Select("1").From("resource_drafts d").Join("approval_requests a", "a.id = d.approval_id")
	draft.Where(draft.Equal("d.resource_type", "kb"), "d.resource_id = expert_knowledge_bases.kb_id", draft.Equal("a.action", "create"))
	b.Where(b.Equal("expert_id", expert), b.NotExists(draft))
	bound := make(map[string]bool)
	err := q.accessRows(ctx, b, "kb_id", ids, func(row storage.Row) error {
		var id string
		if err := row.Scan(&id); err != nil {
			return err
		}
		bound[id] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return bound, nil
}

func (q reads) accessRows(ctx context.Context, base *sb.SelectBuilder, key string, ids []string, scan func(storage.Row) error) error {
	const batchSize = 512
	for batch := range slices.Chunk(ids, batchSize) {
		b := base
		if len(ids) > batchSize {
			b = base.Clone()
		}
		stmt, args := b.Where(b.In(key, sb.Flatten(batch)...)).Build()
		rows, err := q.db.Query(ctx, stmt, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			if err := scan(rows); err != nil {
				rows.Close()
				return err
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}
