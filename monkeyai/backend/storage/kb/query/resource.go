package query

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

const (
	accessColumns   = "id, ownership_type, owner_user_id, enabled"
	stateColumns    = accessColumns + ", revision, embedding_model_id, embedding_dimension"
	resourceColumns = stateColumns + ", name, description, created_by_user_id, fusion_config, created_at, updated_at, avatar_s3_key"
)

func (q reads) resourceRow(ctx context.Context, id, columns string, lock bool) storage.Row {
	b := q.flavor.NewSelectBuilder()
	b.Select(columns).From("knowledge_bases").Where(b.Equal("id", id))
	if lock {
		b.ForUpdate()
	}
	stmt, args := b.Build()
	return q.db.QueryRow(ctx, stmt, args...)
}

func (q reads) KnowledgeBase(ctx context.Context, id string) (kbstore.KnowledgeBase, error) {
	var k kbstore.KnowledgeBase
	err := q.resourceRow(ctx, id, accessColumns, false).Scan(&k.ID, &k.OwnershipType, &k.OwnerUserID, &k.Enabled)
	if err != nil {
		return kbstore.KnowledgeBase{}, err
	}
	return k, nil
}

func (q reads) ResourceState(ctx context.Context, id string) (kbstore.ResourceState, error) {
	return q.resourceState(ctx, id, false)
}

func (q *Queries) LockResourceState(ctx context.Context, id string) (kbstore.ResourceState, error) {
	return q.resourceState(ctx, id, true)
}

func (q reads) resourceState(ctx context.Context, id string, lock bool) (kbstore.ResourceState, error) {
	var k kbstore.ResourceState
	err := q.resourceRow(ctx, id, stateColumns, lock).Scan(&k.ID, &k.OwnershipType, &k.OwnerUserID, &k.Enabled,
		&k.Revision, &k.EmbeddingModelID, &k.EmbeddingDimension)
	if err != nil {
		return kbstore.ResourceState{}, err
	}
	return k, nil
}

func (q reads) Resource(ctx context.Context, id string) (kbstore.Resource, error) {
	return q.resource(ctx, id, false)
}

func (q *Queries) LockResource(ctx context.Context, id string) (kbstore.Resource, error) {
	return q.resource(ctx, id, true)
}

func (q reads) resource(ctx context.Context, id string, lock bool) (kbstore.Resource, error) {
	return scanResource(q.resourceRow(ctx, id, resourceColumns, lock))
}

func scanResource(row storage.Row) (kbstore.Resource, error) {
	var k kbstore.Resource
	err := row.Scan(&k.ID, &k.OwnershipType, &k.OwnerUserID, &k.Enabled,
		&k.Revision, &k.EmbeddingModelID, &k.EmbeddingDimension, &k.Name, &k.Description, &k.CreatedBy,
		&k.FusionConfig, &k.CreatedAt, &k.UpdatedAt, &k.AvatarKey)
	if err != nil {
		return kbstore.Resource{}, err
	}
	return k, nil
}
