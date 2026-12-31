package query

import (
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	sb "github.com/huandu/go-sqlbuilder"
)

// 私有嵌入，避免调用方单独替换事务查询的读取连接。
type reads struct {
	external bool
	db       storage.Queryer
	flavor   sb.Flavor
}

type Reads struct{ reads }

func NewReads(db storage.Queryer, flavor sb.Flavor) Reads {
	return Reads{reads{db: db, flavor: flavor}}
}

type Queries struct {
	reads
	exec storage.Executor
}

func New(db storage.Executor, flavor sb.Flavor) *Queries {
	return &Queries{reads: reads{db: db, flavor: flavor}, exec: db}
}

func NewExternal(db storage.Executor, flavor sb.Flavor) *Queries {
	q := New(db, flavor)
	q.external = true
	return q
}

func ExternalReads(db storage.Queryer, flavor sb.Flavor) Reads {
	return Reads{reads{db: db, flavor: flavor, external: true}}
}
