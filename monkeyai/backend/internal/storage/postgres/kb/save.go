package kb

import (
	"context"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

// SaveWriter 只允许写入绑定目标的内容和头像。
type SaveWriter interface {
	DefaultEmbedding(context.Context) (string, int, error)
	Save(context.Context, kbstore.ResourcePatch) error
	SetAvatar(context.Context, string) error
}

type saveWriter struct {
	tx                   pgx.Tx
	actor, id, ownership string
	create               bool
}

type SaveTarget struct {
	saveWriter
	Current kbstore.Resource
	Role    string
}

func LockSave(ctx context.Context, tx pgx.Tx, actor, id, ownership string, create bool) (SaveTarget, error) {
	var target SaveTarget
	if !create {
		row, err := New(tx).LockResource(ctx, id)
		if err != nil {
			return SaveTarget{}, err
		}
		target.Current = row
		id = row.ID
	}
	role, err := lockActorRole(ctx, tx, actor)
	if err != nil {
		return SaveTarget{}, err
	}
	target.Role = role
	target.saveWriter = saveWriter{tx: tx, actor: actor, id: id, ownership: ownership, create: create}
	return target, nil
}

func (s SaveTarget) ID() string { return s.id }

func (s saveWriter) DefaultEmbedding(ctx context.Context) (string, int, error) {
	model, err := New(s.tx).SelectKbEmbeddingModel(ctx, "")
	return model.ID, int(model.Dimension), err
}

func (s saveWriter) Save(ctx context.Context, p kbstore.ResourcePatch) error {
	if s.create {
		return CreateResource(ctx, s.tx, &s.id, &s.actor, s.ownership, p)
	}
	return New(s.tx).UpdateResource(ctx, &s.id, p)
}

func CreateResource(ctx context.Context, tx pgx.Tx, id, actor *string, ownership string, p kbstore.ResourcePatch) error {
	if !p.Enabled.Set {
		p.Enabled.Value = new(true)
	}
	return New(tx).CreateResource(ctx, kbstore.ResourceCreate{
		ID: id, ActorID: actor, OwnershipType: ownership,
		Name: p.Name.Value, Description: p.Description.Value, Enabled: p.Enabled.Value,
		EmbeddingModelID: p.EmbeddingModelID.Value, EmbeddingDimension: p.EmbeddingDimension.Value,
		FusionConfig: p.FusionConfig,
	})
}

func (s saveWriter) SetAvatar(ctx context.Context, key string) error {
	return New(s.tx).SetAvatar(ctx, kbstore.Avatar{ID: s.id, AvatarS3Key: key})
}
