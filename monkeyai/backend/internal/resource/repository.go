package resource

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

type Reads struct {
	Get  func(context.Context, string) (Object, error)
	Page func(context.Context, []byte) ([][]byte, error)
}

type Writes struct {
	Lock          func(context.Context, string) (Object, error)
	Save          func(context.Context, Object, bool) error
	Delete, Touch func(context.Context, string) error
	SetEnabled    func(context.Context, string, bool, Object) error
}

// 仅供直接以 JSON 参数执行 sqlc 查询的资源模块使用。
type Repository interface {
	GetResource(context.Context, string) ([]byte, error)
	LockResource(context.Context, string) ([]byte, error)
	PageResources(context.Context, []byte) ([][]byte, error)
	CreateResource(context.Context, []byte) error
	UpdateResource(context.Context, []byte) error
	DeleteResource(context.Context, string) error
	TouchResource(context.Context, string) error
	SetResourceEnabled(context.Context, []byte) error
}

func NewSQLCRUD(s *Store, bind func(Queryer) Repository, d Definition) *CRUD {
	d.Read = func(q Queryer) Reads {
		db := bind(q)
		return Reads{Page: db.PageResources, Get: func(ctx context.Context, id string) (Object, error) {
			return DecodeObject(db.GetResource(ctx, id))
		}}
	}
	d.Write = func(tx pgx.Tx) Writes {
		db := bind(tx)
		return Writes{
			Lock: func(ctx context.Context, id string) (Object, error) { return DecodeObject(db.LockResource(ctx, id)) },
			Save: func(ctx context.Context, fields Object, create bool) error {
				data, err := json.Marshal(fields)
				if err != nil {
					return err
				}
				if create {
					return db.CreateResource(ctx, data)
				}
				return db.UpdateResource(ctx, data)
			},
			Delete: db.DeleteResource, Touch: db.TouchResource,
			SetEnabled: func(ctx context.Context, id string, enabled bool, overrides Object) error {
				update := Object{"id": id, "enabled": enabled}
				if overrides != nil {
					update["admin_overrides"] = overrides
				}
				data, err := json.Marshal(update)
				if err != nil {
					return err
				}
				return db.SetResourceEnabled(ctx, data)
			},
		}
	}
	return NewCRUD(s, d)
}
