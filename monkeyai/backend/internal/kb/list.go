package kb

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

type listInput struct {
	actor      string
	filter     resource.CatalogFilter
	tags       []string
	page, size int
	drafts     bool
}

type adminPage struct {
	items []resource.Object
	next  string
}

type listResult struct {
	listInput
	items   []resource.Object
	pending resource.ClientDrafts
}

func (s *Service) readAdminList(ctx context.Context, f kbstore.ResourceFilter) (adminPage, error) {
	var out adminPage
	actor := adminID(ctx)
	if actor == "" {
		return out, resource.NotFound
	}
	if f.Limit < 1 || f.Limit > 500 {
		return out, resource.Invalid("limit 必须在 1—500 之间")
	}
	err := catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
		if err := requireAdmin(ctx, v, actor); err != nil {
			return err
		}
		limit := f.Limit
		f.Limit++
		rows, err := v.PageResources(ctx, f)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			out.next = rows[limit-1].ID
		}
		out.items = make([]resource.Object, 0, len(rows))
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		counts, err := v.Summaries(ctx, ids)
		if err != nil {
			return err
		}
		for _, row := range rows {
			item, err := projectResource(ctx, v, row, counts[row.ID])
			if err != nil {
				return err
			}
			out.items = append(out.items, item)
		}
		return nil
	})
	if err != nil {
		return adminPage{}, resource.AsError(err)
	}
	return out, nil
}

func memberPage(p listResult) resource.Object {
	items := p.items
	for i, item := range items {
		items[i] = publicKBList(item, p.actor)
	}
	items = resource.FilterTags(items, p.tags)
	if len(p.pending) > 0 {
		items = p.pending.Merge(items, p.pending.CreateIDs(p.filter, p.tags))
	}
	resource.StableByName(items)
	return resource.Object{"knowledge_bases": resource.PageSlice(items, p.page, p.size), "total_count": len(items), "page": p.page, "page_size": p.size}
}

func (s *Service) readMemberList(ctx context.Context, in listInput) (listResult, error) {
	return s.readList(ctx, in, false)
}

func (s *Service) readList(ctx context.Context, in listInput, search bool) (listResult, error) {
	out := listResult{listInput: in, items: []resource.Object{}}
	if in.actor == "" {
		return out, resource.NotFound
	}
	err := catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
		active, err := v.ActorActive(ctx, in.actor)
		if err != nil || !active {
			return err
		}
		if in.drafts {
			out.pending, err = v.Drafts(ctx, in.actor)
			if err != nil {
				return err
			}
		}
		catalog, err := v.Catalog(ctx)
		if err != nil {
			return err
		}
		books := make([]kbstore.KnowledgeBase, 0, len(catalog))
		for _, row := range catalog {
			if row.Enabled && in.filter.Matches(row.OwnershipType, row.OwnerUserID, in.actor, row.Name, row.Description) {
				books = append(books, row.KnowledgeBase)
			}
		}
		check := independent
		if search {
			check = searchPermissions
		}
		rights, err := check(ctx, v, in.actor, books)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(books))
		for _, book := range books {
			if rights[book.ID].CanRead {
				ids = append(ids, book.ID)
			}
		}
		rows, err := v.ScopedResources(ctx, ids)
		if err != nil {
			return err
		}
		counts, err := v.Summaries(ctx, ids)
		if err != nil {
			return err
		}
		for _, row := range rows {
			permission := rights[row.ID]
			if !permission.CanRead {
				continue
			}
			item, err := projectResource(ctx, v, row, counts[row.ID])
			if err != nil {
				return err
			}
			item["permissions"] = permission
			out.items = append(out.items, item)
		}
		return nil
	})
	if err != nil {
		return listResult{}, resource.AsError(err)
	}
	return out, nil
}

// 只有检索候选集可以使用当前请求已核验的专家委托。
func (s *Service) ListAccessible(ctx context.Context, actor string) ([]resource.Object, error) {
	result, err := s.readList(ctx, listInput{actor: actor}, true)
	return result.items, err
}

func (s *Service) listAccessible(ctx context.Context, actor string, filter resource.CatalogFilter) ([]resource.Object, error) {
	result, err := s.readMemberList(ctx, listInput{actor: actor, filter: filter})
	return result.items, err
}
