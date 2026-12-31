package kb

import (
	"context"
	"errors"
	"fmt"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/usecase"
)

type adminChange struct {
	actor, id, match string
	enabled          bool
}

func adminCommand(store catalogStore, action string) usecase.Handler[adminChange, string] {
	authorize := func(ctx context.Context, tx adminTx, in adminChange) (func(context.Context) error, error) {
		if err := lockAdminChange(ctx, tx, in, action); err != nil {
			return nil, err
		}
		switch action {
		case "enabled":
			return func(ctx context.Context) error { return tx.SetEnabled(ctx, in.enabled) }, nil
		case "delete":
			return tx.Delete, nil
		default:
			return nil, errors.New("未知的知识库管理操作")
		}
	}
	return usecase.Command(store.WithinAdmin, authorize,
		func(ctx context.Context, apply func(context.Context) error, _ adminChange) error { return apply(ctx) },
		func(ctx context.Context, tx adminTx, _ func(context.Context) error) (string, error) {
			return tx.Audit(ctx, action)
		},
	)
}

func adminActor(ctx context.Context, actor string) bool {
	if _, agent := identity.PrincipalFromContext(ctx); agent || actor == "" {
		return false
	}
	_, ok := identity.UserFromContext(ctx)
	return !ok || adminID(ctx) == actor
}

func lockAdminChange(ctx context.Context, tx adminTx, in adminChange, action string) error {
	if in.id == "" || !adminActor(ctx, in.actor) {
		return resource.NotFound
	}
	item, role, err := tx.Lock(ctx, in.actor, in.id)
	if err != nil {
		return err
	}
	if role != "admin" {
		return resource.NotFound
	}
	if item.OwnershipType != "system" {
		if action == "enabled" {
			return resource.Invalid("个人资源仅允许治理删除")
		}
		return resource.Invalid("个人知识库仅允许治理删除")
	}
	if err := tx.RequireEditable(ctx); err != nil {
		return err
	}
	if in.match != fmt.Sprintf(`"%d"`, item.Revision) {
		return resource.Conflict
	}
	return nil
}
