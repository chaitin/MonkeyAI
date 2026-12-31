package query

import (
	"context"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

func (q reads) ListResources(ctx context.Context) ([]kbstore.Resource, error) {
	return q.resources(ctx, nil)
}

func (q reads) Catalog(ctx context.Context) ([]kbstore.CatalogEntry, error) {
	return collect(ctx, q, func(r storage.Row, k *kbstore.CatalogEntry) error {
		return r.Scan(&k.ID, &k.OwnershipType, &k.OwnerUserID, &k.Enabled, &k.Name, &k.Description)
	}, "SELECT "+accessColumns+",name,description FROM knowledge_bases WHERE enabled ORDER BY lower(name),id")
}
func (q reads) ScopedResources(ctx context.Context, ids []string) ([]kbstore.Resource, error) {
	b := q.flavor.NewSelectBuilder().Select(resourceColumns).From("knowledge_bases").Where("enabled")
	rows := make(map[string]kbstore.Resource, len(ids))
	if err := q.accessRows(ctx, b, "id", ids, func(row storage.Row) error {
		k, err := scanResource(row)
		if err != nil {
			return err
		}
		rows[k.ID] = k
		return nil
	}); err != nil {
		return nil, err
	}
	out := make([]kbstore.Resource, 0, len(rows))
	for _, id := range ids {
		if k, ok := rows[id]; ok {
			out = append(out, k)
			delete(rows, id)
		}
	}
	return out, nil
}

func (q reads) PageResources(ctx context.Context, filter kbstore.ResourceFilter) ([]kbstore.Resource, error) {
	return q.resources(ctx, &filter)
}

func (q reads) resources(ctx context.Context, f *kbstore.ResourceFilter) ([]kbstore.Resource, error) {
	b := q.flavor.NewSelectBuilder()
	b.Select(resourceColumns).From("knowledge_bases")
	if f != nil {
		if f.Ownership != "" {
			b.Where(b.Equal("ownership_type", f.Ownership))
		}
		if f.Enabled != nil {
			b.Where(b.Equal("enabled", *f.Enabled))
		}
		if f.TagIDs != nil {
			tags := q.flavor.NewSelectBuilder()
			tags.Select("1").From("resource_tags rt").Join("tags tag", "tag.id = rt.tag_id")
			tags.Where(tags.Equal("rt.resource_type", "kb"), "rt.resource_id = knowledge_bases.id", tags.IsNull("tag.deleted_at"), tags.In(q.idText("rt.tag_id"), sb.Flatten(f.TagIDs)...))
			b.Where(b.Exists(tags))
		}
		if f.Search != "" {
			b.Where(b.Or("position(lower("+b.Var(f.Search)+") in lower(name)) > 0", "position(lower("+b.Var(f.Search)+") in lower(description)) > 0"))
		}
		if f.Cursor != "" {
			cursor := q.flavor.NewSelectBuilder()
			cursor.Select("lower(cursor_kb.name)", "cursor_kb.id").From("knowledge_bases cursor_kb").Where(cursor.Equal(q.idText("cursor_kb.id"), f.Cursor))
			b.Where("(lower(name), id) > (" + b.Var(cursor) + ")")
		}
		b.Limit(max(0, f.Limit))
	}
	b.OrderBy("lower(name)", "id")
	stmt, args := b.Build()
	rows, err := q.db.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []kbstore.Resource{}
	for rows.Next() {
		item, err := scanResource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// 游标和标签按规范文本精确匹配。非法 UUID 不应触发驱动转换或回到首页。
func (q reads) idText(column string) string {
	if q.flavor == sb.MySQL {
		return "CAST(" + column + " AS BINARY)"
	}
	return "CAST(" + column + " AS TEXT)"
}
