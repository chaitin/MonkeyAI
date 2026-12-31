package kb

import (
	"context"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/database"
	identitysqlc "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity/sqlc"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb/query"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// 调用方可以读取当前快照，不能替换其中的查询连接。
type View interface {
	Resolve(context.Context, string, []kbstore.Hit, []string, bool) ([]map[string]any, error)
	ActorRole(context.Context, string) (string, string, error)
	ActorActive(context.Context, string) (bool, error)
	ContentAccess(context.Context, string, string) (int32, error)
	KnowledgeBase(context.Context, string) (kbstore.KnowledgeBase, error)
	Reader(string, string) kbstore.Reader
	Grants(context.Context, string, []string) (map[string]int32, error)
	ExpertBindings(context.Context, string, []string) (map[string]bool, error)
	KnowledgeBases(context.Context, []string) ([]kbstore.KnowledgeBase, error)
	Resource(context.Context, string) (kbstore.Resource, error)
	ResourceState(context.Context, string) (kbstore.ResourceState, error)
	ListResources(context.Context) ([]kbstore.Resource, error)
	Catalog(context.Context) ([]kbstore.CatalogEntry, error)
	ScopedResources(context.Context, []string) ([]kbstore.Resource, error)
	PageResources(context.Context, kbstore.ResourceFilter) ([]kbstore.Resource, error)
	DocumentKB(context.Context, string) (string, error)
	ListKbDocuments(context.Context, string) ([]kbstore.Document, error)
	DocumentNode(context.Context, string, string) (query.Node, error)
	DocumentOriginal(context.Context, string, string) (query.Original, error)
	ImportSource(context.Context, string, string) (query.ImportSource, error)
	Summaries(context.Context, []string) (map[string]kbstore.IndexCounts, error)
}

type view struct {
	db database.Queryer
	query.Reads
}

func (v view) Resolve(ctx context.Context, id string, hits []kbstore.Hit, types []string, external bool) ([]map[string]any, error) {
	if external {
		return External(v.db).ResolveHits(ctx, id, hits, types)
	}
	return v.ResolveHits(ctx, id, hits, types)
}

func (v view) ActorRole(ctx context.Context, actor string) (string, string, error) {
	user, err := identitysqlc.New(v.db).GetUser(ctx, actor)
	return user.Role, user.Status, err
}
