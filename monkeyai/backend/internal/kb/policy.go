package kb

import (
	"context"
	"net/http"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/google/uuid"
)

type readStore interface {
	View(context.Context, func(kbstore.ReadView) error) error
}

type policy struct{ store readStore }

func (p policy) readAdminDocument(ctx context.Context, in documentInput) (kbstore.Document, error) {
	user, ok := identity.UserFromContext(ctx)
	_, agent := identity.PrincipalFromContext(ctx)
	if !ok || agent || user.Role != "admin" || user.Status != "active" || user.ID == "" {
		return kbstore.Document{}, resource.NotFound
	}
	return p.readDocument(ctx, in, func(v kbstore.ReadView) (bool, error) {
		role, status, err := v.ActorRole(ctx, user.ID)
		return role == "admin" && status == "active", err
	})
}

func (p policy) readMemberDocument(ctx context.Context, in documentInput) (kbstore.Document, error) {
	if in.actor == "" {
		return kbstore.Document{}, resource.NotFound
	}
	in.kbID = strings.TrimSpace(in.kbID)
	return p.readDocument(ctx, in, func(v kbstore.ReadView) (bool, error) {
		kb, err := v.KnowledgeBase(ctx, in.kbID)
		if err != nil || kb.ID != in.kbID {
			return false, err
		}
		perm, err := contentPermissions(ctx, v, kb, in.actor, nil)
		return perm.CanRead, err
	})
}

func (p policy) readDocument(ctx context.Context, in documentInput, allowed func(kbstore.ReadView) (bool, error)) (kbstore.Document, error) {
	// 旧接口按文档上规范化的父库 ID 严格匹配，错误父库统一隐藏。
	id, err := uuid.Parse(in.kbID)
	if err != nil || id.String() != in.kbID || in.docID == "" {
		return kbstore.Document{}, resource.NotFound
	}
	var doc kbstore.Document
	err = p.store.View(ctx, func(v kbstore.ReadView) error {
		ok, err := allowed(v)
		if err != nil {
			return err
		}
		if !ok {
			return resource.NotFound
		}
		doc, err = v.Reader(in.kbID, in.docID).Document(ctx)
		return err
	})
	if err != nil {
		failure := resource.AsError(err)
		if failure.Status == http.StatusNotFound {
			return kbstore.Document{}, resource.NotFound
		}
		return kbstore.Document{}, failure
	}
	return doc, nil
}

func contentPermissions(ctx context.Context, r kbstore.AccessReader, kb kbstore.KnowledgeBase, actor string, delegated func() (bool, error)) (Permissions, error) {
	var p Permissions
	active, err := r.ActorActive(ctx, actor)
	if err != nil || !active {
		return p, err
	}
	owner := kb.OwnershipType == "user" && kb.OwnerUserID == actor
	p.CanManagePermissions, p.CanManageKnowledgeBase, p.CanDeleteKnowledgeBase = owner, owner, owner
	if !kb.Enabled {
		return p, nil
	}
	if kb.OwnershipType == "system" {
		ok, err := r.CanUseSystem(ctx, actor)
		if err != nil || !ok {
			return p, err
		}
	}
	level := int32(2)
	if !owner {
		level, err = r.ContentAccess(ctx, actor, kb.ID)
		if err != nil {
			return p, err
		}
		if level == 0 && delegated != nil {
			ok, err := delegated()
			if err != nil {
				return p, err
			}
			if ok {
				level = 1
			}
		}
	}
	p.CanRead, p.CanWriteContent = level > 0, level > 1
	if p.CanWriteContent {
		p.EffectiveAccessLevel = "read_write"
	} else if p.CanRead {
		p.EffectiveAccessLevel = "read_only"
	}
	return p, nil
}
