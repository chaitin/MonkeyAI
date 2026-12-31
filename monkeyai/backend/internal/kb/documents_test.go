package kb

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDocumentLookupAndLocks(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s, book, id := seedLearningKB(t, pool, actor, OperationLearn, "pending")
	other := resource.ID()
	reviewExec(t, pool, ctx, `INSERT INTO knowledge_bases(id,name,owner_user_id,created_by_user_id) VALUES($1,'其他',$2,$2)`, other, actor)
	if err := s.learnDocument(ctx, id, kbstore.Job{KbID: other, ID: resource.ID()}); !errors.Is(err, errDocumentChanged) {
		t.Fatalf("错误库的任务不应进入租约检查：%v", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	q := pgkb.New(tx)
	if _, err := q.LockDocumentState(ctx, other, id); err != pgx.ErrNoRows {
		t.Fatalf("锁定未限制父库：%v", err)
	}
	if _, err := q.DocumentOriginal(ctx, other, id); err != pgx.ErrNoRows {
		t.Fatalf("原件未限制父库：%v", err)
	}
	if _, err := q.DocumentNode(ctx, other, id); err != pgx.ErrNoRows {
		t.Fatalf("节点未限制父库：%v", err)
	}
	if src, err := q.ImportSource(ctx, book, id); err != nil || src.StorageKey != nil || src.CreatedBy != actor {
		t.Fatalf("导入来源空值不符：%v", err)
	}
	if _, err = tx.Exec(ctx, `UPDATE knowledge_base_documents SET position=1.25, storage_key='   ',revision=3 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if orig, err := q.DocumentOriginal(ctx, book, id); err != nil || orig.StorageKey == nil || *orig.StorageKey != "   " || orig.ID != id || orig.KBID != book {
		t.Fatalf("原件未保留事务内的键或目标：%v", err)
	}
	rows, err := q.ListKbDocuments(ctx, book)
	if err != nil || len(rows) != 1 || rows[0].ID != id || !rows[0].HasOriginal || rows[0].Position != 1.25 || rows[0].Revision != 3 || rows[0].Content != "" {
		t.Fatalf("列表未读到事务内的文档元数据：%v", err)
	}
	if states, err := q.DocumentStates(ctx, book); err != nil || len(states) != 1 || states[0].ID != id || states[0].Revision != rows[0].Revision || states[0].ParentID != nil {
		t.Fatalf("树和学习状态与文档版本不一致：%v", err)
	}
	if rows, err := q.ListKbDocuments(ctx, other); err != nil || len(rows) != 0 {
		t.Fatalf("文档列表未限制在目标知识库：%v", err)
	}
	if pos, err := siblingPosition(ctx, tx, book, nil, id); err != nil || pos != 1.25 {
		t.Fatalf("相邻节点位置：%v", err)
	}
	if _, err := siblingPosition(ctx, tx, other, nil, id); err == nil || resource.AsError(err).Status != 400 {
		t.Fatalf("跨库相邻节点应拒绝：%v", err)
	}
	if _, err := siblingPosition(ctx, tx, book, nil, resource.ID()); err != pgx.ErrNoRows {
		t.Fatalf("缺失节点应保留原始错误：%v", err)
	}
	if err := checkParent(ctx, tx, other, id); !errors.Is(err, pgx.ErrNoRows) || resource.AsError(err).Status != 400 {
		t.Fatalf("跨库父目录未保留未命中原因：%v", err)
	}
	if err := checkParent(ctx, tx, book, id); err == nil || resource.AsError(err).Status != 400 {
		t.Fatalf("普通文档不能作为父节点：%v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := q.DocumentOriginal(ctx, book, id); err != pgx.ErrTxClosed {
		t.Fatalf("快照外仍能获取原件：%v", err)
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	src, err := lockLearningSource(ctx, tx, book, id)
	if err != nil || src.String("created_by_user_id") != actor || src.String("content") != "old content" || objectInt64(src["revision"]) != 1 {
		t.Fatalf("学习源的作者、正文或版本不符：%v", err)
	}
	for _, p := range []struct{ stmt, arg string }{
		{"SELECT id FROM knowledge_bases WHERE id=$1 FOR UPDATE NOWAIT", book},
		{"SELECT id FROM knowledge_base_documents WHERE id=$1 FOR UPDATE NOWAIT", id},
	} {
		_, err := pool.Exec(ctx, p.stmt, p.arg)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
			t.Fatalf("学习事务未持有行锁：%s %v", p.stmt, err)
		}
	}
}

func TestDocumentRevisionInTransaction(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s, kbID, docID := seedLearningKB(t, pool, actor, OperationLearn, "pending")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var before int32
	if err := tx.QueryRow(ctx, `UPDATE knowledge_base_documents SET revision = revision + 1 WHERE id = $1 RETURNING revision - 1`, docID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	queries := pgkb.New(tx)
	if got, err := queries.DocumentRevision(ctx, kbID, docID); err != nil || got != before+1 {
		t.Fatalf("未读到本事务内的新版本: revision=%d err=%v", got, err)
	}
	if _, err := queries.DocumentRevision(ctx, resource.ID(), docID); err != pgx.ErrNoRows {
		t.Fatalf("父库不匹配应原样返回 pgx.ErrNoRows: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := queries.DocumentRevision(ctx, kbID, docID); err != pgx.ErrTxClosed {
		t.Fatalf("已关闭的事务不得改用连接池: %v", err)
	}
	doc, err := s.GetDocument(ctx, docID)
	if err != nil || objectInt64(doc["revision"]) != int64(before) {
		t.Fatalf("回滚后文档版本改变: revision=%v err=%v", doc["revision"], err)
	}
}

func TestLearnedKBIDs(t *testing.T) {
	items := []resource.Object{
		{"id": "learned-int64", "indexed_count": int64(2)},
		{"id": "learned-float64", "indexed_count": float64(1)},
		{"id": "empty", "indexed_count": int64(0), "learned_count": int64(1)},
		{"id": "relearning", "indexed_count": int64(1), "learned_count": int64(0)},
		{"id": "missing"},
		{"indexed_count": int64(1)},
	}
	if got, want := learnedKBIDs(items), []string{"learned-int64", "learned-float64", "relearning"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("learnedKBIDs() = %v, want %v", got, want)
	}
}

func TestNormalizeSearchInputLimits(t *testing.T) {
	if _, err := normalizeSearchInput(SearchInput{Query: "q", TopK: 21}); err == nil {
		t.Fatal("top_k 超过 20 应返回错误")
	}
	if input, err := normalizeSearchInput(SearchInput{Query: "q", TopK: 20}); err != nil || input.TopK != 20 {
		t.Fatalf("top_k=20 应通过: %+v, %v", input, err)
	}
	if _, err := normalizeSearchInput(SearchInput{Query: strings.Repeat("字", 4001)}); err == nil {
		t.Fatal("超过 4000 字符的查询应返回错误")
	}
}

func TestPublicDocumentSummaryExcludesContent(t *testing.T) {
	item := resource.Object{
		"id":      "document-1",
		"kb_id":   "kb-1",
		"title":   "制度",
		"content": "不应出现在文档列表中",
		"status":  "learned",
	}
	got := publicDocumentSummary(item)
	if _, ok := got["content"]; ok {
		t.Fatal("文档列表不应返回正文")
	}
	if got.String("id") != "document-1" || got.String("status") != "learned" {
		t.Fatalf("文档元数据不完整: %v", got)
	}
}

func TestFilterDocumentPage(t *testing.T) {
	items := []kbstore.Document{
		{ID: "1", Title: "差旅制度", FileName: new("travel.pdf"), SourceType: "file", Status: "learned", Content: "正文 1"},
		{ID: "2", Title: "差旅报销", FileName: new("reimburse.pdf"), SourceType: "file", Status: "learning", Content: "正文 2"},
		{ID: "3", Title: "员工手册", FileName: new("handbook.pdf"), SourceType: "file", Status: "learned", Content: "正文 3"},
		{ID: "4", Title: "差旅说明", FileName: new("travel.txt"), FileType: new("txt"), SourceType: "text", Status: "learned", Content: "正文 4"},
	}

	page, err := (&Service{}).filterDocumentPage(items, DocumentListFilter{Query: "TRAVEL", Status: "learned", SourceType: "file", Page: 1, PageSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalCount != 1 || page.Page != 1 || page.PageSize != 1 || len(page.Items) != 1 || page.Items[0].String("id") != "1" {
		t.Fatalf("筛选和分页结果不正确: %+v", page)
	}
	if _, ok := page.Items[0]["content"]; ok {
		t.Fatal("不可编辑文档列表不应包含 content 字段")
	}

	page, err = (&Service{}).filterDocumentPage(items, DocumentListFilter{Query: "差旅", Page: 2, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalCount != 3 || len(page.Items) != 1 || page.Items[0].String("id") != "4" {
		t.Fatalf("第二页结果不正确: %+v", page)
	}

	if _, ok := page.Items[0]["content"]; ok {
		t.Fatal("可编辑文档列表不应包含 content 字段")
	}
	page, err = (&Service{}).filterDocumentPage(items, DocumentListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalCount != 4 || len(page.Items) != 4 || page.Page != 1 || page.PageSize != documentDefaultPageSize {
		t.Fatalf("默认分页结果不正确: %+v", page)
	}

	for _, filter := range []DocumentListFilter{
		{Status: "unknown"},
		{SourceType: "unknown"},
		{Page: -1},
		{PageSize: documentMaxPageSize + 1},
	} {
		if _, err := (&Service{}).filterDocumentPage(items, filter); err == nil {
			t.Fatalf("非法筛选参数应返回错误: %+v", filter)
		}
	}
}
