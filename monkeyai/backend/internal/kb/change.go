package kb

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

type tagWriter interface {
	SaveTags(context.Context, any) error
}

type relationWriter interface {
	tagWriter
	SaveGrants(context.Context, any) error
}

type adminTx interface {
	relationWriter
	Lock(context.Context, string, string) (kbstore.ResourceState, string, error)
	LockSave(context.Context, string, string) (pgkb.SaveTarget, error)
	RequireEditable(context.Context) error
	SetEnabled(context.Context, bool) error
	Delete(context.Context) error
	Audit(context.Context, string) (string, error)
}

type memberTx interface {
	tagWriter
	BeginSave(context.Context, string, string) (resource.ContentSave, error)
	LockContent(context.Context, string, string, bool) (pgkb.SaveTarget, error)
	RequireEditable(context.Context) error
	QueueDraft(context.Context, string, resource.Object, resource.Object) (resource.Object, error)
	Audit(context.Context, string) (string, error)
	ClearDraft(context.Context) error
}

type change struct {
	tx        pgx.Tx
	actor, id string
}

type adminChangeTx struct{ change }
type memberChangeTx struct{ change }

func (s catalogStore) WithinAdmin(ctx context.Context, fn func(adminTx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(&adminChangeTx{change{tx: tx}}) })
}
func (s catalogStore) WithinMemberSave(ctx context.Context, fn func(memberTx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(&memberChangeTx{change{tx: tx}}) })
}

func (t *adminChangeTx) Lock(ctx context.Context, actor, id string) (kbstore.ResourceState, string, error) {
	if t.id != "" {
		return kbstore.ResourceState{}, "", resource.Conflict
	}
	state, role, err := pgkb.LockAdmin(ctx, t.tx, actor, id)
	if err == nil {
		t.actor, t.id = actor, state.ID
	}
	return state, role, err
}
func (t *adminChangeTx) LockSave(ctx context.Context, actor, id string) (pgkb.SaveTarget, error) {
	create := id == ""
	if create {
		id = resource.ID()
	}
	return t.lock(ctx, actor, id, "system", create)
}
func (t *memberChangeTx) BeginSave(ctx context.Context, actor, id string) (resource.ContentSave, error) {
	return resource.BeginContentSave(ctx, t.tx, actor, "kb", id)
}
func (t *memberChangeTx) LockContent(ctx context.Context, actor, id string, create bool) (pgkb.SaveTarget, error) {
	return t.lock(ctx, actor, id, "user", create)
}
func (t *change) lock(ctx context.Context, actor, id, ownership string, create bool) (pgkb.SaveTarget, error) {
	if t.id != "" {
		return pgkb.SaveTarget{}, resource.Conflict
	}
	target, err := pgkb.LockSave(ctx, t.tx, actor, id, ownership, create)
	if err == nil {
		t.actor, t.id = actor, target.ID()
	}
	return target, err
}
func (t *change) RequireEditable(ctx context.Context) error {
	return resource.RequireEditable(ctx, t.tx, "kb", t.id)
}
func (t *change) SaveTags(ctx context.Context, raw any) error {
	return resource.SaveTags(ctx, t.tx, "kb", t.id, t.actor, raw)
}
func (t *change) Audit(ctx context.Context, action string) (string, error) {
	if err := resource.Audit(ctx, t.tx, t.actor, "kb", t.id, action); err != nil {
		return "", err
	}
	return t.id, nil
}
func (t *memberChangeTx) QueueDraft(ctx context.Context, action string, summary, draft resource.Object) (resource.Object, error) {
	return resource.QueueDraft(ctx, t.tx, t.actor, "kb", t.id, action, summary, draft)
}
func (t *memberChangeTx) ClearDraft(ctx context.Context) error {
	return resource.ClearDraft(ctx, t.tx, t.actor, "kb", t.id)
}
func (t *adminChangeTx) SaveGrants(ctx context.Context, raw any) error {
	return resource.SaveKbGrants(ctx, t.tx, t.id, t.actor, raw, false)
}
func (t *adminChangeTx) SetEnabled(ctx context.Context, enabled bool) error {
	return pgkb.New(t.tx).SetEnabled(ctx, &t.id, &enabled)
}
func (t *adminChangeTx) Delete(ctx context.Context) error {
	if err := deleteContents(ctx, t.tx, t.id); err != nil {
		return err
	}
	return pgkb.New(t.tx).DeleteResource(ctx, t.id)
}

// 个人库还需在删除库记录之前清理审批。
func deleteContents(ctx context.Context, tx pgx.Tx, id string) error {
	if err := pgkb.DeleteContents(ctx, tx, id); err != nil {
		return err
	}
	return resource.DeleteRelations(ctx, tx, "kb", id)
}
