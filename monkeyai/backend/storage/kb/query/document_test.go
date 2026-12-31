package query

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/storage"
	sb "github.com/huandu/go-sqlbuilder"
)

type documentDB struct {
	ctx   context.Context
	stmt  string
	args  []any
	calls int
	err   error
}

func (db *documentDB) Query(context.Context, string, ...any) (storage.Rows, error) {
	panic("单行查询不应调用多行接口")
}

func (db *documentDB) QueryRow(ctx context.Context, stmt string, args ...any) storage.Row {
	db.ctx, db.stmt, db.args = ctx, stmt, args
	db.calls++
	return db
}

func (db *documentDB) Scan(dest ...any) error {
	if db.err != nil {
		return db.err
	}
	if len(dest) == 1 {
		*dest[0].(*int32) = 23
		return nil
	}
	*dest[0].(*string) = db.args[1].(string)
	*dest[1].(*string) = db.args[0].(string)
	*dest[7].(*string) = "正文"
	*dest[15].(*int32) = 23
	*dest[21].(**string) = new("private/key")
	return nil
}

func TestDocumentReader(t *testing.T) {
	const book, doc = "库'_%?", "文档$1"
	for _, tc := range []struct {
		flavor sb.Flavor
		where  string
	}{
		{sb.PostgreSQL, "WHERE kb_id = $1 AND id = $2"},
		{sb.MySQL, "WHERE kb_id = ? AND id = ?"},
	} {
		t.Run(tc.flavor.String(), func(t *testing.T) {
			db := &documentDB{}
			q := NewReads(struct{ storage.Queryer }{db}, tc.flavor)
			r := q.Reader(book, doc)
			_ = q.Reader("其他库", "其他文档")
			got, err := r.Document(t.Context())
			if err != nil || db.calls != 1 || got.KBID != book || got.ID != doc || got.Content != "正文" || got.Revision != 23 || !got.HasOriginal {
				t.Fatalf("详情扫描结果不符：%+v %v", got, err)
			}
			db.err = errors.New("未找到")
			if _, err := r.Document(t.Context()); err != db.err || db.calls != 2 {
				t.Fatalf("未保留原始错误或发生重试：%v", err)
			}
			if !strings.HasSuffix(db.stmt, ", storage_key FROM knowledge_base_documents "+tc.where) ||
				!reflect.DeepEqual(db.args, []any{book, doc}) || strings.Contains(db.stmt, "*") || strings.Contains(db.stmt, "content_sha256") {
				t.Fatalf("未限定目标或选列：%s %v", db.stmt, db.args)
			}
		})
	}
}

func TestDocumentProjections(t *testing.T) {
	const book, doc = "库'_%?", "文档$1"
	for _, tc := range []struct {
		flavor      sb.Flavor
		scope, byID string
	}{
		{sb.PostgreSQL, "kb_id = $1 AND id = $2", "id = $1"},
		{sb.MySQL, "kb_id = ? AND id = ?", "id = ?"},
	} {
		t.Run(tc.flavor.String(), func(t *testing.T) {
			failure := errors.New("扫描失败")
			db := &documentDB{err: failure}
			q := New(db, tc.flavor)
			ctx := t.Context()
			check := func(err error, columns, where string, args ...any) {
				t.Helper()
				if err != failure || db.calls != 1 || db.ctx != ctx || !reflect.DeepEqual(db.args, args) || db.stmt != "SELECT "+columns+" FROM knowledge_base_documents WHERE "+where {
					t.Fatalf("投影、条件或原始错误不符：%s %v", db.stmt, err)
				}
				db.calls = 0
			}
			_, err := q.DocumentKB(ctx, doc)
			check(err, "kb_id", tc.byID, doc)
			_, err = q.DocumentNode(ctx, book, doc)
			check(err, "node_type, parent_id, position", tc.scope, book, doc)
			_, err = q.DocumentOriginal(ctx, book, doc)
			check(err, "id, kb_id, node_type, file_type, storage_key", tc.scope, book, doc)
			_, err = q.ImportSource(ctx, book, doc)
			check(err, "created_by_user_id, storage_key", tc.scope, book, doc)
			_, err = q.LockDocumentState(ctx, book, doc)
			check(err, "id, kb_id, node_type, status, revision, chunk_count", tc.scope+" FOR UPDATE", book, doc)
			_, err = q.LockLearningSource(ctx, book, doc)
			check(err, "id, kb_id, node_type, revision, file_type, content, created_by_user_id", tc.scope+" FOR UPDATE", book, doc)
			_, err = q.LockDocumentState(ctx, "", doc)
			check(err, "id, kb_id, node_type, status, revision, chunk_count", tc.scope+" FOR UPDATE", "", doc)
		})
	}
}

func TestDocumentRevision(t *testing.T) {
	const kbID, docID = "库'_%?", "文档$1"
	for _, tc := range []struct {
		flavor sb.Flavor
		where  string
	}{
		{sb.PostgreSQL, "kb_id = $1 AND id = $2"},
		{sb.MySQL, "kb_id = ? AND id = ?"},
	} {
		t.Run(tc.flavor.String(), func(t *testing.T) {
			db := &documentDB{}
			q := New(db, tc.flavor)
			ctx := t.Context()
			got, err := q.DocumentRevision(ctx, kbID, docID)
			if err != nil || got != 23 || db.calls != 1 || db.ctx != ctx {
				t.Fatalf("版本回读不符: revision=%d calls=%d err=%v", got, db.calls, err)
			}
			if db.stmt != "SELECT revision FROM knowledge_base_documents WHERE "+tc.where || !reflect.DeepEqual(db.args, []any{kbID, docID}) {
				t.Fatalf("版本查询或绑定参数不符: %s %v", db.stmt, db.args)
			}
			db.err = errors.New("扫描失败")
			if got, err := q.DocumentRevision(ctx, kbID, docID); err != db.err || got != 0 || db.calls != 2 {
				t.Fatalf("失败不得包装错误、复用旧值或重试: revision=%d calls=%d err=%v", got, db.calls, err)
			}
		})
	}
}
