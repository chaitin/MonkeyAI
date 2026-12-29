package kb

import (
	"context"

	identitysqlc "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/kb/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb/query"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

type DocumentView struct {
	access
	query.Reads
}

func (s *Store) View(ctx context.Context, fn func(kbstore.ReadView) error) error {
	return s.ViewDocuments(ctx, func(v DocumentView) error { return fn(v) })
}

func (s *Store) ViewDocuments(ctx context.Context, fn func(DocumentView) error) error {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
		return fn(Read(tx))
	})
}

// 授权查询迁移前复用现有 sqlc，读快照和旧事务共用同一组事实。
type access struct{ db resource.Queryer }

func Access(db resource.Queryer) kbstore.AccessReader { return access{db} }

func (a access) ActorActive(ctx context.Context, actor string) (bool, error) {
	return sqlc.New(a.db).KbActorActive(ctx, actor)
}

func (v DocumentView) ActorRole(ctx context.Context, actor string) (string, string, error) {
	user, err := identitysqlc.New(v.db).GetUser(ctx, actor)
	return user.Role, user.Status, err
}

func (a access) CanUseSystem(ctx context.Context, actor string) (bool, error) {
	return resource.CanUseSystem(ctx, a.db, actor)
}

func (a access) ContentAccess(ctx context.Context, actor, kbID string) (int32, error) {
	return sqlc.New(a.db).KbContentAccess(ctx, sqlc.KbContentAccessParams{Actor: actor, KbID: kbID})
}

func (v DocumentView) KnowledgeBase(ctx context.Context, id string) (kbstore.KnowledgeBase, error) {
	item, err := resource.DecodeObject(sqlc.New(v.db).GetKbResource(ctx, id))
	if err != nil {
		return kbstore.KnowledgeBase{}, err
	}
	return Library(item), nil
}

func Library(item resource.Object) kbstore.KnowledgeBase {
	return kbstore.KnowledgeBase{ID: item.String("id"), OwnershipType: item.String("ownership_type"),
		OwnerUserID: item.String("owner_user_id"), Enabled: item.Bool("enabled")}
}
