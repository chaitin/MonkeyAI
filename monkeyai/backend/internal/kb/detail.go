package kb

import (
	"context"
	"errors"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

type detailInput struct{ actor, id string }

type editDetail struct {
	actor string
	item  resource.Object
	draft *resource.EditDraft
}

func editableFields() []string {
	return []string{"name", "description", "fusion_config", "tag_ids", avatarChangeKey}
}

func (s *Service) readItem(ctx context.Context, read func(catalogView) (resource.Object, error)) (resource.Object, error) {
	var item resource.Object
	err := catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
		var err error
		item, err = read(v)
		return err
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (s *Service) readAdminDetail(ctx context.Context, id string) (resource.Object, error) {
	actor := adminID(ctx)
	if actor == "" {
		return nil, resource.NotFound
	}
	item, err := s.readItem(ctx, func(v catalogView) (resource.Object, error) {
		if err := requireAdmin(ctx, v, actor); err != nil {
			return nil, err
		}
		return readResource(ctx, v, id)
	})
	if err != nil {
		return nil, resource.AsError(err)
	}
	return item, nil
}

func readResource(ctx context.Context, v catalogView, id string) (resource.Object, error) {
	row, err := v.Resource(ctx, id)
	if err != nil {
		return nil, err
	}
	return resourceItem(ctx, v, row)
}

func (s *Service) readOwned(ctx context.Context, in detailInput) (resource.Object, error) {
	in.id = strings.TrimSpace(in.id)
	if in.actor == "" || in.id == "" {
		return nil, resource.NotFound
	}
	item, err := s.readItem(ctx, func(v catalogView) (resource.Object, error) {
		row, err := v.Resource(ctx, in.id)
		if err != nil {
			return nil, err
		}
		if !ownedBy(row.KnowledgeBase, in.actor) {
			return nil, resource.NotFound
		}
		if err := requireActive(ctx, v, in.actor); err != nil {
			return nil, err
		}
		return resourceItem(ctx, v, row)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errors.Join(resource.NotFound.WithCause(err), resource.NotFound)
	}
	return item, err
}

func (s *Service) readEdit(ctx context.Context, in detailInput) (editDetail, error) {
	if in.actor == "" || in.id == "" {
		return editDetail{}, resource.NotFound
	}
	var draft *resource.EditDraft
	item, err := s.readItem(ctx, func(v catalogView) (resource.Object, error) {
		if err := requireActive(ctx, v, in.actor); err != nil {
			return nil, err
		}
		var err error
		draft, err = v.EditDraft(ctx, in.actor, in.id)
		if err != nil {
			return nil, err
		}
		if draft != nil && draft.Action == "create" {
			return resource.Object{"id": in.id, "name": draft.Payload["name"], "ownership_type": "user", "enabled": false}, nil
		}
		row, err := v.Resource(ctx, in.id)
		if err != nil {
			return nil, err
		}
		rights, err := independent(ctx, v, in.actor, []kbstore.KnowledgeBase{row.KnowledgeBase})
		if err != nil {
			return nil, err
		}
		return memberItem(ctx, v, row, rights[row.ID])
	})
	if err != nil {
		return editDetail{}, resource.AsError(err)
	}
	return editDetail{actor: in.actor, item: item, draft: draft}, nil
}

func editFields(d editDetail) resource.Object {
	out := d.item
	if d.draft == nil || d.draft.Action != "create" {
		out = publicKBDetail(out, d.actor)
	}
	if d.draft != nil {
		d.draft.Attach(out, editableFields())
	}
	return out
}

// 仅授权管理和头像预检允许首份未发布的创建草稿；执行入口必须有正式记录。
func ownedState(ctx context.Context, v catalogView, actor, id string) (*kbstore.ResourceState, error) {
	if actor == "" || id == "" {
		return nil, resource.NotFound
	}
	if err := requireActive(ctx, v, actor); err != nil {
		return nil, err
	}
	state, err := v.ResourceState(ctx, id)
	if err == nil {
		if !ownedBy(state.KnowledgeBase, actor) {
			return nil, resource.NotFound
		}
		return &state, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	draft, err := v.EditDraft(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if draft == nil || draft.Action != "create" {
		return nil, resource.NotFound
	}
	return nil, nil
}
