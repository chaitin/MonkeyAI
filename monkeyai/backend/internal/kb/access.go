package kb

import (
	"context"
	"slices"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

func ownedBy(k kbstore.KnowledgeBase, actor string) bool {
	return actor != "" && k.OwnershipType == "user" && k.OwnerUserID == actor
}

func permissionsFor(k kbstore.KnowledgeBase, actor string, level int32) Permissions {
	owner := ownedBy(k, actor)
	p := Permissions{CanManagePermissions: owner, CanManageKnowledgeBase: owner, CanDeleteKnowledgeBase: owner}
	if !k.Enabled {
		return p
	}
	if owner {
		level = 2
	}
	p.CanRead, p.CanWriteContent = level > 0, level > 1
	if p.CanWriteContent {
		p.EffectiveAccessLevel = "read_write"
	} else if p.CanRead {
		p.EffectiveAccessLevel = "read_only"
	}
	return p
}

// 单项读取与写入共用判定，写事务通过 ContentAccess 锁住授权事实。
func contentPermissions(ctx context.Context, r kbstore.AccessReader, k kbstore.KnowledgeBase, actor string) (Permissions, error) {
	active, err := r.ActorActive(ctx, actor)
	if err != nil || !active {
		return Permissions{}, err
	}
	if !k.Enabled || ownedBy(k, actor) {
		return permissionsFor(k, actor, 0), nil
	}
	if k.OwnershipType == "system" {
		ok, err := r.CanUseSystem(ctx, actor)
		if err != nil || !ok {
			return Permissions{}, err
		}
	}
	level, err := r.ContentAccess(ctx, actor, k.ID)
	if err != nil {
		return Permissions{}, err
	}
	return permissionsFor(k, actor, level), nil
}

// 调用方已在同一快照中核验账号，普通成员权限不含专家委托。
func independent(ctx context.Context, v catalogView, actor string, books []kbstore.KnowledgeBase) (map[string]Permissions, error) {
	system := false
	if slices.ContainsFunc(books, func(k kbstore.KnowledgeBase) bool { return k.Enabled && k.OwnershipType == "system" }) {
		var err error
		system, err = v.CanUseSystem(ctx, actor)
		if err != nil {
			return nil, err
		}
	}
	ids := make([]string, 0, len(books))
	for _, k := range books {
		if k.Enabled && !ownedBy(k, actor) && (k.OwnershipType != "system" || system) {
			ids = append(ids, k.ID)
		}
	}
	levels, err := v.Grants(ctx, actor, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Permissions, len(books))
	for _, k := range books {
		if k.OwnershipType != "system" || system {
			out[k.ID] = permissionsFor(k, actor, levels[k.ID])
		}
	}
	return out, nil
}

func searchPermissions(ctx context.Context, v catalogView, actor string, books []kbstore.KnowledgeBase) (map[string]Permissions, error) {
	rights, err := independent(ctx, v, actor, books)
	expert := resource.ScopedExpert(ctx)
	if err != nil || expert == "" || len(books) == 0 {
		return rights, err
	}
	owner, err := v.ExpertOwner(ctx, actor)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, k := range books {
		if p, eligible := rights[k.ID]; eligible && k.Enabled && !p.CanRead {
			ids = append(ids, k.ID)
		}
	}
	if len(ids) == 0 {
		return rights, nil
	}
	bound, err := v.ExpertBindings(ctx, expert, ids)
	if err != nil {
		return nil, err
	}
	if len(bound) == 0 {
		return rights, nil
	}
	active, err := v.ActorActive(ctx, owner)
	if err != nil || !active {
		return rights, err
	}
	targets := make([]kbstore.KnowledgeBase, 0, len(bound))
	for _, k := range books {
		if bound[k.ID] {
			targets = append(targets, k)
		}
	}
	source, err := independent(ctx, v, owner, targets)
	if err != nil {
		return nil, err
	}
	for _, k := range targets {
		if source[k.ID].CanRead {
			rights[k.ID] = permissionsFor(k, actor, 1)
		}
	}
	return rights, nil
}
