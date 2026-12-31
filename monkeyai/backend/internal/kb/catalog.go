package kb

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/audit"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// 仅在这里将知识库和资源能力绑定到同一个快照或事务。用例不持有连接。
type catalogStore struct{ pool *pgxpool.Pool }

type catalogView interface {
	pgkb.View
	CanUseSystem(context.Context, string) (bool, error)
	ExpertOwner(context.Context, string) (string, error)
	Drafts(context.Context, string) (resource.ClientDrafts, error)
	EditDraft(context.Context, string, string) (*resource.EditDraft, error)
	Relations(context.Context, resource.Object) error
}

type catalogReader struct {
	pgkb.View
	db resource.Queryer
}

func bindView(db resource.Queryer) catalogView { return catalogReader{View: pgkb.Read(db), db: db} }

func (s catalogStore) Snapshot(ctx context.Context, fn func(catalogView) error) error {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error { return fn(bindView(tx)) })
}

func (s catalogStore) View(ctx context.Context, fn func(kbstore.ReadView) error) error {
	return s.Snapshot(ctx, func(v catalogView) error { return fn(v) })
}

func (v catalogReader) CanUseSystem(ctx context.Context, actor string) (bool, error) {
	return resource.CanUseSystem(ctx, v.db, actor)
}
func (v catalogReader) ExpertOwner(ctx context.Context, actor string) (string, error) {
	return resource.ScopedExpertOwner(ctx, v.db, actor)
}
func (v catalogReader) Drafts(ctx context.Context, actor string) (resource.ClientDrafts, error) {
	return resource.ReadClientDrafts(ctx, v.db, actor, "kb")
}
func (v catalogReader) EditDraft(ctx context.Context, actor, id string) (*resource.EditDraft, error) {
	return resource.ReadEditDraft(ctx, v.db, actor, "kb", id)
}
func (v catalogReader) Relations(ctx context.Context, item resource.Object) error {
	return resource.LoadRelations(ctx, v.db, "kb", item)
}

type editTx struct {
	*pgkb.Edit
	tx pgx.Tx
}

func (s catalogStore) WithinEdit(ctx context.Context, fn func(kbstore.EditTx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(editTx{Edit: pgkb.BindEdit(tx), tx: tx}) })
}

func (e editTx) CanUseSystem(ctx context.Context, actor string) (bool, error) {
	if err := e.LockSystemAccess(ctx, actor); err != nil {
		return false, err
	}
	return resource.CanUseSystem(ctx, e.tx, actor)
}

func (e editTx) AuditUpdate(ctx context.Context) (kbstore.Document, error) {
	actor, book, doc := e.Target()
	if err := auditDocument(ctx, e.tx, actor, book, doc, "update"); err != nil {
		return kbstore.Document{}, err
	}
	return pgkb.Read(e.tx).Reader(book, doc).Document(ctx)
}

func auditDocument(ctx context.Context, tx pgx.Tx, actor, book, doc, action string) error {
	if actor == "" {
		return nil
	}
	if action != "delete" {
		if err := pgkb.New(tx).TouchKbDocumentAuthor(ctx, kbstore.Author{ID: doc, UpdatedByUserID: &actor}); err != nil {
			return err
		}
	}
	return audit.Write(ctx, tx, audit.Event{ActorID: actor, Category: "resource", Action: action, TargetType: "kb", TargetID: book, Params: resource.Object{"document_id": doc}})
}
