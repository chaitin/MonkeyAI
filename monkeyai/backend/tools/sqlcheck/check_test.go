package sqlcheck

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

type fixtureImporter struct {
	types.Importer
	contracts *types.Package
}

func (i fixtureImporter) Import(path string) (*types.Package, error) {
	if path == i.contracts.Path() {
		return i.contracts, nil
	}
	return i.Importer.Import(path)
}

func TestQueryBoundary(t *testing.T) {
	const adapter = "internal/storage/postgres/kb"
	rules := Rules{Driver: "internal/storage/postgres", Adapters: map[string]string{"kb": adapter}}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, "../../storage/executor.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	cfg := types.Config{Importer: importer.Default()}
	contracts, err := cfg.Check(storage, fs, []*ast.File{file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	imp := fixtureImporter{cfg.Importer, contracts}
	const useStorage = `import s "github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
`
	for _, tc := range []struct {
		name, path, code string
		want             int
	}{
		{"业务直连", "internal/kb", `import alias "database/sql"
func f(db *alias.DB) { db.Query("SELECT 1") }`, 1},
		{"事务方法值", "internal/kb", `import "database/sql"
func f(tx *sql.Tx) { run := tx.ExecContext; _, _ = run(nil, "DELETE FROM x") }`, 1},
		{"自定义接口", "internal/kb", `import "database/sql"
type reader interface{ QueryRow(string, ...any) *sql.Row }
func f(db reader) { db.QueryRow("SELECT 1") }`, 1},
		{"伪装成生成目录", "internal/kb/sqlc", `import "database/sql"
func f(tx *sql.Tx) { tx.Exec("UPDATE x SET y=1") }`, 1},
		{"专属适配器", adapter, `import "database/sql"
func f(tx *sql.Tx, stmt string, args []any) { tx.QueryRowContext(nil, stmt, args...) }`, 0},
		{"子目录不能继承执行权", adapter + "/helper", `import "database/sql"
func f(tx *sql.Tx) { tx.QueryContext(nil, "SELECT 1") }`, 1},
		{"共享更新使用受限执行器", "storage/kb/query", useStorage + `func f(db s.Executor) { db.Exec(nil, "UPDATE x SET y=1") }`, 0},
		{"公共适配器", "internal/storage/postgres", `import "database/sql"
func f(tx *sql.Tx) { tx.QueryRowContext(nil, "SELECT 1") }`, 0},
		{"公共适配器子目录不继承", "internal/storage/postgres/helper", `import "database/sql"
func f(tx *sql.Tx) { tx.QueryRowContext(nil, "SELECT 1") }`, 1},
		{"本地同名执行器不能绕过检查", "storage/kb/query", `import "context"
type Executor interface{ Exec(context.Context, string, ...any) (int64,error) }
func f(db Executor) { db.Exec(nil, "UPDATE x SET y=1") }`, 1},
		{"业务自建写入旁路", "internal/kb", `import "context"
type writer interface{ Exec(context.Context, string, ...any) (int64,error) }
func f(db writer) { run:=db.Exec; run(nil, "UPDATE x SET y=1") }`, 1},
		{"共享多行查询", "storage/kb/query", useStorage + `func f(db s.Queryer) { db.Query(nil, "SELECT 1") }`, 0},
		{"事务多行方法值", "storage/kb/query", useStorage + `func f(db s.Executor) { run:=db.Query;run(nil,"SELECT 1") }`, 0},
		{"业务不能直接读取多行", "internal/kb", useStorage + `func f(db s.Queryer) {db.Query(nil,"SELECT 1")}`, 2},
		{"借用公共多行类型", "storage/kb/query", useStorage + `import "context"
type bypass interface{ Query(context.Context,string,...any)(s.Rows,error) }
func f(db bypass) {db.Query(nil,"SELECT 1")}`, 1},
		{"自建多行执行器", "storage/kb/query", `import "context"
type Rows interface{ Next() bool; Scan(...any) error; Close(); Err() error }
type Queryer interface{ Query(context.Context,string,...any)(Rows,error) }
func f(db Queryer) {db.Query(nil,"SELECT 1")}`, 1},
		{"共享查询使用受限执行器", "storage/kb/query", useStorage + `func f(db s.Queryer) { db.QueryRow(nil, "SELECT 1").Scan() }`, 0},
		{"事务执行器也可读", "storage/kb/query", useStorage + `type reader = s.Executor
func f(db reader) { db.QueryRow(nil, "SELECT 1").Scan() }`, 0},
		{"业务不能直接调用公共查询", "internal/kb", useStorage + `func f(db s.Queryer) { run:=db.QueryRow; run(nil, "SELECT 1") }`, 2},
		{"自建接口借用公共行类型", "storage/kb/query", useStorage + `import "context"
type bypass interface{ QueryRow(context.Context, string, ...any) s.Row }
func f(db bypass) { db.QueryRow(nil, "SELECT 1") }`, 1},
		{"不能在模块重建旧读取契约", "storage/kb/query", `import "context"
type Row interface{ Scan(...any) error }
type Executor interface{ QueryRow(context.Context, string, ...any) Row }
func f(db Executor) { db.QueryRow(nil, "SELECT 1").Scan() }`, 1},
		{"共享包自行定义执行入口", "storage/kb/query", `import "context"
type Row interface{ Scan(...any) error }
type bypass interface{ QueryRow(context.Context, string, ...any) Row }
func f(db bypass) { run := db.QueryRow; run(nil, "SELECT 1") }`, 1},
		{"共享包直连驱动", "storage/kb/query", `import alias "database/sql"
func f(tx *alias.Tx) { tx.QueryRowContext(nil, "SELECT 1") }`, 2},
		{"非数据库查询", "internal/kb", `import usecase "net/url"
func f(u *usecase.URL) { _ = u.Query(); _ = usecase.QueryEscape("a") }`, 0},
		{"业务同名方法", "internal/kb", `type usecase struct{}
func (usecase) Query(a, b string) {}
func f(u usecase) { u.Query("a", "b") }`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseFile(fs, "test.go", "package fixture\n"+tc.code, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			problems, err := rules.checkPackage(fs, imp, tc.path, []*ast.File{file})
			if err != nil {
				t.Fatal(err)
			}
			if len(problems) != tc.want {
				t.Fatalf("预期 %d 项违规，实际 %v", tc.want, problems)
			}
		})
	}
}

func TestImportBoundary(t *testing.T) {
	const adapter = "internal/storage/mysql/kb"
	const query = storage + "/kb/query"
	rules := Rules{Driver: "internal/storage/mysql", Adapters: map[string]string{"kb": adapter, "other": "internal/storage/mysql/other"}}
	for _, tc := range []struct {
		path, dep string
		allowed   bool
	}{
		{"internal/kb", builder, false},
		{"internal/kb", storage, false},
		{"storage/kb/query", backend + "/internal/resource", false},
		{"storage/kb/query", backend + "/internal/database", false},
		{"storage/kb/query", backend + "/internal/storage/postgres", false},
		{"storage/kb/query/sub", storage, false},
		{"storage", backend + "/internal/resource", false},
		{"storage", "github.com/jackc/pgx/v5", false},
		{rules.Driver, storage, true},
		{rules.Driver, backend + "/internal/database", false},
		{rules.Driver, query, false},
		{rules.Driver, builder, false},
		{"storage/kb/query", storage, true},
		{"storage/other/query", storage, true},
		{"storage/unknown/query", storage, false},
		{"internal/storage/mysql/other", query, false},
		{adapter, storage + "/other/query", false},
		{"internal/kb", query, false},
		{"storage/kb", query, false},
		{"storage/kb/query", builder, true},
		{"storage/kb/query", "github.com/jackc/pgx/v5/pgxpool", false},
		{"storage/kb/query", "database/sql", false},
		{"storage/kb/query", "github.com/go-sql-driver/mysql", false},
		{"storage/kb/query", "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/kb/sqlc", false},
		{"storage/kb/query", "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/mcp/sqlc/connector", false},
		{adapter, query, true},
		{adapter, backend + "/internal/resource", false},
		{adapter, backend + "/internal/resource/sqlc", false},
		{"internal/storage/postgres/kb", backend + "/internal/resource", false},
		{"internal/storage/postgres/kb", backend + "/internal/database", true},
		{"internal/kb", backend + "/internal/resource", true},
		{adapter, builder, true},
		{"internal/storage/qdrant", query, false},
	} {
		if rules.allowedImport(tc.path, tc.dep) != tc.allowed {
			t.Errorf("导入边界不符: %s → %s", tc.path, tc.dep)
		}
	}
}
