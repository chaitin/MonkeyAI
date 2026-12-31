package query

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	sb "github.com/huandu/go-sqlbuilder"
)

func (db *documentDB) Exec(ctx context.Context, stmt string, args ...any) (int64, error) {
	db.ctx, db.stmt, db.args = ctx, stmt, args
	db.calls++
	if db.err != nil {
		return 0, db.err
	}
	return 1, nil
}

func TestTransactionBinding(t *testing.T) {
	for field := range reflect.TypeFor[Queries]().Fields() {
		if field.IsExported() {
			t.Fatalf("不允许外部替换事务依赖 %s", field.Name)
		}
	}
}

func TestBoundDocumentUpdate(t *testing.T) {
	for _, tc := range []struct {
		flavor sb.Flavor
		where  string
	}{
		{sb.PostgreSQL, "WHERE kb_id = $5 AND id = $6 AND revision = $7"},
		{sb.MySQL, "WHERE kb_id = ? AND id = ? AND revision = ?"},
	} {
		t.Run(tc.flavor.String(), func(t *testing.T) {
			db := &documentDB{}
			q := New(db, tc.flavor)
			w := q.Writer("book", "doc", 3)
			_ = q.Writer("other", "other", 4)
			ctx := t.Context()
			meta := kbstore.Metadata{Title: "标题'", SourceType: "text"}
			const body = "正文'?$1"
			n, err := w.UpdateBody(ctx, meta, body)
			if err != nil || n != 1 || db.calls != 1 || db.ctx != ctx || strings.Contains(db.stmt, body) ||
				!strings.Contains(db.stmt, "revision = revision + 1") || !strings.Contains(db.stmt, "learned_at = NULL") ||
				strings.Contains(db.stmt, "file_name") || !strings.HasSuffix(db.stmt, tc.where) ||
				!reflect.DeepEqual(db.args, []any{meta.Title, "text", int64(len(body)), body, "book", "doc", int32(3)}) {
				t.Fatalf("正文更新条件或绑定不符：%s %v", db.stmt, err)
			}
			meta.FileName, meta.MimeType, meta.SizeBytes = new("a.txt"), new("text/plain"), 42
			db.err = errors.New("驱动错误")
			if n, err = w.UpdateMetadata(ctx, meta); err != db.err || n != 0 || db.calls != 2 ||
				strings.Contains(db.stmt, "content =") || strings.Contains(db.stmt, "status =") ||
				!reflect.DeepEqual(db.args, []any{meta.Title, "text", int64(42), "a.txt", "text/plain", "book", "doc", int32(3)}) {
				t.Fatalf("元数据更新内容或原始错误不符：%s %v", db.stmt, err)
			}
			db.err = nil
			if doc, err := q.LockDocument(ctx, "book", "doc"); err != nil || doc.KBID != "book" || doc.ID != "doc" || !strings.HasSuffix(db.stmt, " FOR UPDATE") {
				t.Fatalf("加锁读取未限定目标：%s %v", db.stmt, err)
			}
		})
	}
}
