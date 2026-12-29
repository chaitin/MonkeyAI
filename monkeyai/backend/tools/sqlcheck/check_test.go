package sqlcheck

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"testing"
)

func TestQueryBoundary(t *testing.T) {
	const adapter = "internal/storage/postgres/kb"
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
		{"共享更新使用受限执行器", "storage/kb/query", `import "context"
type Executor interface{ Exec(context.Context, string, ...any) (int64,error) }
func f(db Executor) { db.Exec(nil, "UPDATE x SET y=1") }`, 0},
		{"业务自建写入旁路", "internal/kb", `import "context"
type writer interface{ Exec(context.Context, string, ...any) (int64,error) }
func f(db writer) { run:=db.Exec; run(nil, "UPDATE x SET y=1") }`, 1},
		{"共享查询使用受限执行器", "storage/kb/query", `import "context"
type Row interface{ Scan(...any) error }
type Executor interface{ QueryRow(context.Context, string, ...any) Row }
func f(db Executor) { db.QueryRow(nil, "SELECT 1").Scan() }`, 0},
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
			fs := token.NewFileSet()
			file, err := parser.ParseFile(fs, "test.go", "package fixture\n"+tc.code, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			problems, err := checkPackage(fs, importer.Default(), tc.path, adapter, []*ast.File{file})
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
	for _, tc := range []struct {
		path, dep string
		allowed   bool
	}{
		{"internal/kb", builder, false},
		{"internal/kb", query, false},
		{"storage/kb", query, false},
		{"storage/kb/query", builder, true},
		{"storage/kb/query", "github.com/jackc/pgx/v5/pgxpool", false},
		{"storage/kb/query", "database/sql", false},
		{"storage/kb/query", "github.com/go-sql-driver/mysql", false},
		{"storage/kb/query", "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/kb/sqlc", false},
		{"storage/kb/query", "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/mcp/sqlc/connector", false},
		{adapter, query, true},
		{adapter, builder, true},
		{"internal/storage/qdrant", query, false},
	} {
		if allowedImport(tc.path, adapter, tc.dep) != tc.allowed {
			t.Errorf("导入边界不符: %s → %s", tc.path, tc.dep)
		}
	}
}
