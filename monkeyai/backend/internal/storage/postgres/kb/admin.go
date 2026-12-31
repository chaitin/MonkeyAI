package kb

import (
	"context"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

func LockAdmin(ctx context.Context, tx pgx.Tx, actor, id string) (kbstore.ResourceState, string, error) {
	state, err := New(tx).LockResourceState(ctx, id)
	if err != nil {
		return kbstore.ResourceState{}, "", err
	}
	role, err := lockActorRole(ctx, tx, actor)
	if err != nil {
		return kbstore.ResourceState{}, "", err
	}
	return state, role, nil
}

func lockActorRole(ctx context.Context, tx pgx.Tx, actor string) (string, error) {
	var role string
	err := tx.QueryRow(ctx, `SELECT role FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL FOR SHARE`, actor).Scan(&role)
	return role, err
}

func DeleteContents(ctx context.Context, tx pgx.Tx, id string) error {
	queries := New(tx)
	if err := queries.DeleteKbLearningJobsByKb(ctx, id); err != nil {
		return err
	}
	if err := queries.DeleteKbChunksByKb(ctx, id); err != nil {
		return err
	}
	return queries.SoftDeleteKbDocumentsByKb(ctx, id)
}
