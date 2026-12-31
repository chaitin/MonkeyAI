package query

import (
	"context"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

func nullable[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

func (q *Queries) CreateResource(ctx context.Context, in kbstore.ResourceCreate) error {
	b := q.flavor.NewInsertBuilder().InsertInto("knowledge_bases")
	b.Cols("id", "owner_user_id", "created_by_user_id", "ownership_type", "name", "description",
		"enabled", "embedding_model_id", "embedding_dimension", "fusion_config")
	b.Values(nullable(in.ID), nullable(in.ActorID), nullable(in.ActorID), in.OwnershipType, nullable(in.Name), nullable(in.Description),
		nullable(in.Enabled), nullable(in.EmbeddingModelID), nullable(in.EmbeddingDimension), string(in.FusionConfig))
	stmt, args := b.Build()
	_, err := q.exec.Exec(ctx, stmt, args...)
	return err
}

func (q *Queries) UpdateResource(ctx context.Context, id *string, p kbstore.ResourcePatch) error {
	b := q.flavor.NewUpdateBuilder().Update("knowledge_bases")
	b.Set(b.Incr("revision"), b.Assign("updated_at", sb.Raw("CURRENT_TIMESTAMP")))
	if p.Name.Set {
		b.SetMore(b.Assign("name", nullable(p.Name.Value)))
	}
	if p.Description.Set {
		b.SetMore(b.Assign("description", nullable(p.Description.Value)))
	}
	if p.Enabled.Set {
		b.SetMore(b.Assign("enabled", nullable(p.Enabled.Value)))
	}
	if p.EmbeddingModelID.Set {
		b.SetMore(b.Assign("embedding_model_id", nullable(p.EmbeddingModelID.Value)))
	}
	if p.EmbeddingDimension.Set {
		b.SetMore(b.Assign("embedding_dimension", nullable(p.EmbeddingDimension.Value)))
	}
	if p.FusionConfig != nil {
		b.SetMore(b.Assign("fusion_config", string(p.FusionConfig)))
	}
	b.Where(b.Equal("id", nullable(id)))
	stmt, args := b.Build()
	_, err := q.exec.Exec(ctx, stmt, args...)
	return err
}

func (q *Queries) TouchResource(ctx context.Context, id string) error {
	return q.UpdateResource(ctx, &id, kbstore.ResourcePatch{})
}

func (q *Queries) SetEnabled(ctx context.Context, id *string, enabled *bool) error {
	return q.UpdateResource(ctx, id, kbstore.ResourcePatch{Enabled: kbstore.ResourceField[bool]{Set: true, Value: enabled}})
}

func (q *Queries) DeleteResource(ctx context.Context, id string) error {
	b := q.flavor.NewDeleteBuilder().DeleteFrom("knowledge_bases")
	b.Where(b.Equal("id", id))
	stmt, args := b.Build()
	_, err := q.exec.Exec(ctx, stmt, args...)
	return err
}
