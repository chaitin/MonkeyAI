package kb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"

	"github.com/aws/smithy-go"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/go-chi/chi/v5"
)

func TestStorageQuota(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	s.backfill.Store(quotaReady)
	r := chi.NewRouter()
	hash := sha256.Sum256([]byte(actor))
	if _, err := pool.Exec(ctx, "INSERT INTO browser_sessions(token_hash,user_id,authentication_method,expires_at) VALUES($1,$2,'password',now()+interval '1 hour')", hex.EncodeToString(hash[:]), actor); err != nil {
		t.Fatal(err)
	}
	r.Use(identity.NewService(pool, nil, "").RequireBrowser)
	s.registerConcurrencyConfig(r)
	s.RegisterAgent(r)
	put := func(extra string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("PUT", "/kb-concurrency", strings.NewReader(`{"learning_concurrency":1,"image_concurrency":2`+extra+"}"))
		req.AddCookie(&http.Cookie{Name: "monkeyai_session", Value: actor})
		r.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	for _, bad := range []string{"null", "1", "-1000000", "1000001000000", "1.5"} {
		put(`,"per_user_storage_limit_bytes":`+bad, 400)
	}
	put(`,"per_user_storage_limit_bytes":1000000`, 200)
	put("", 200)
	if n, e := storageLimit(ctx, pool); e != nil || n != 1000000 {
		t.Fatal(n, e)
	}
	results := make(chan error, 2)
	start := make(chan struct{})
	var target string
	for _, name := range []string{"one", "two"} {
		book, err := s.CreateUserKB(ctx, actor, resource.Object{"name": name})
		if err != nil {
			t.Fatal(err)
		}
		target = book.String("id")
		go func() {
			<-start
			_, e := s.CreateUserDocument(ctx, actor, DocumentInput{KbID: book.String("id"), Title: name, Content: strings.Repeat("汉", 200000), SizeBytes: 1})
			results <- e
		}()
	}
	close(start)
	var rejected int
	for range 2 {
		if e := <-results; e != nil {
			if resource.AsError(e).Code != quotaCode {
				t.Fatal(e)
			}
			rejected++
		}
	}
	if n, e := ownerUsage(ctx, pool, actor); e != nil || n != 600000 || rejected != 1 {
		t.Fatal(n, e, rejected)
	}
	req := httptest.NewRequest("GET", "/kb/info", nil)
	req.AddCookie(&http.Cookie{Name: "monkeyai_session", Value: actor})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "\"available_bytes\":400000") {
		t.Fatal(w.Body.String())
	}
	store := quotaStorage{&avatarStorage{files: map[string][]byte{}}}
	s.WithStorage(store).WithAnyDoc(AnyDocConfig{SigningKey: strings.Repeat("k", 32)})
	c := importContext{Actor: actor, KB: target}
	if _, err := s.uploadFileImport(ctx, c, "full.txt", []byte(strings.Repeat("x", 400001)), false); err == nil || resource.AsError(err).Code != quotaCode || len(store.files) != 0 {
		t.Fatal("precheck", err)
	}
	out, err := s.uploadFileImport(ctx, c, "large.txt", []byte(strings.Repeat("a", 250000)), false)
	if err != nil {
		t.Fatal(err)
	}
	c, err = s.verifyImport(out.String("import_context"), "import")
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.startFileImport(ctx, c, fileImportInput{})
	if err != nil || result.String("code") != quotaCode || result.Bool("retryable") || result.String("import_context") == "" {
		t.Fatal(result, err)
	}
	if _, err = s.callMCPFileImport(ctx, actor, "kb_upload_file", map[string]any{"kb_id": target, "import_context": result.String("import_context")}); err == nil || resource.AsError(err).Code != quotaCode {
		t.Fatal(err)
	}
	put(`,"per_user_storage_limit_bytes":0`, 200)
	if n, e := storageLimit(ctx, pool); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}

type quotaStorage struct{ *avatarStorage }

func (s quotaStorage) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	r, e := s.avatarStorage.Get(ctx, key)
	if e != nil {
		return nil, &smithy.GenericAPIError{Code: "NoSuchKey"}
	}
	return r, nil
}

func (s quotaStorage) HeadImmutable(ctx context.Context, key string) (int64, string, error) {
	if _, ok := s.files[key]; !ok {
		return 0, "", io.ErrUnexpectedEOF
	}
	return int64(len(s.files[key])), "", nil
}

func TestStorageBackfill(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	store := quotaStorage{&avatarStorage{files: map[string][]byte{}}}
	s := NewService(resource.NewStore(pool), nil).WithStorage(store)
	book, e := s.CreateUserKB(ctx, actor, resource.Object{"name": "history"})
	if e != nil {
		t.Fatal(e)
	}
	id := book.String("id")
	name := strings.Repeat("a", 64) + ".png"
	path := assetURL(id, name)
	body := "![x](" + path + ")\n<img src='" + path + "'>"
	doc, e := s.CreateUserDocument(ctx, actor, DocumentInput{KbID: id, Title: "body", Content: "before"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, "UPDATE knowledge_base_documents SET content=$1,storage_key='example' WHERE id=$2", body, doc.String("id")); e != nil {
		t.Fatal(e)
	}
	partial, e := s.CreateUserDocument(ctx, actor, DocumentInput{KbID: id, Title: "partial", Content: "before"})
	if e != nil {
		t.Fatal(e)
	}
	missing := assetURL(id, strings.Repeat("b", 64)+".png")
	mixed := body + "\n![missing](" + missing + ")"
	if _, e = pool.Exec(ctx, "UPDATE knowledge_base_documents SET content=$1,storage_key='missing' WHERE id=$2", mixed, partial.String("id")); e != nil {
		t.Fatal(e)
	}
	store.files["example"] = []byte("file")
	store.files[assetObjectKey(id, name)] = []byte("image")
	if done, e := s.backfillBatch(ctx); done || e != nil {
		t.Fatal(done, e)
	}
	if done, e := s.backfillBatch(ctx); !done || e != nil {
		t.Fatal(done, e)
	}
	var textBytes, fileBytes, imageBytes int64
	if e := pool.QueryRow(ctx, "SELECT size_bytes,file_size_bytes,image_size_bytes FROM knowledge_base_documents WHERE id=$1", partial.String("id")).Scan(&textBytes, &fileBytes, &imageBytes); e != nil {
		t.Fatal(e)
	}
	if textBytes != int64(len(mixed)) || fileBytes != 0 || imageBytes != 5 || s.backfill.Load() != quotaReady {
		t.Fatalf("partial document sizes: %d %d %d, state %d", textBytes, fileBytes, imageBytes, s.backfill.Load())
	}
	if _, e := s.imageBytes(ctx, id, mixed, "md"); e == nil {
		t.Fatal("live writes must still reject unreadable images")
	}
	if n, e := ownerUsage(ctx, pool, actor); e != nil || n != int64(len(body)+9+len(mixed)+5) {
		t.Fatal(n, e)
	}
	delete(store.files, "example")
	if done, e := s.backfillBatch(ctx); !done || e != nil {
		t.Fatal(done, e)
	}
}

func (s quotaStorage) PutOriginal(ctx context.Context, key string, b []byte, mime, name string) error {
	return s.Put(ctx, key, b, mime)
}

func (s quotaStorage) OriginalInfo(ctx context.Context, key string) (string, string, int64, error) {
	size, _, e := s.HeadImmutable(ctx, key)
	return key, "text/plain", size, e
}

func (s quotaStorage) PresignGet(context.Context, string, time.Duration) (string, error) {
	return "", io.ErrUnexpectedEOF
}

func (s quotaStorage) DeletePrefix(ctx context.Context, prefix string) error {
	return (&assetTestStorage{s.avatarStorage}).DeletePrefix(ctx, prefix)
}

func (s quotaStorage) ModifiedAt(_ context.Context, key string) (time.Time, error) {
	if _, ok := s.files[key]; ok {
		return time.Now().Add(-49 * time.Hour), nil
	}
	return time.Time{}, nil
}

func (s quotaStorage) WalkExpired(_ context.Context, prefix string, _ time.Time, _ *string, visit func(string) error) error {
	for key := range s.files {
		if strings.HasPrefix(key, prefix) {
			if err := visit(key); err != nil {
				return err
			}
		}
	}
	return nil
}

func TestStorageSummarySize(t *testing.T) {
	s := &Service{}
	doc := resource.Object{"node_type": "document", "size_bytes": 42}
	if _, ok := s.agentDocumentSummary(doc)["total_size_bytes"]; ok {
		t.Fatal("详情未查询总大小，不应返回零值")
	}
	for _, n := range []int64{0, 100} {
		doc["total_size_bytes"] = n
		if got := s.agentDocumentSummary(doc)["total_size_bytes"]; got != n {
			t.Fatalf("列表大小为 %v，期望 %d", got, n)
		}
	}
}

func TestStorageCleanup(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	store := quotaStorage{&avatarStorage{files: map[string][]byte{}}}
	s := NewService(resource.NewStore(pool), nil).WithStorage(store)
	book, e := s.CreateUserKB(ctx, actor, resource.Object{"name": "cleanup"})
	if e != nil {
		t.Fatal(e)
	}
	kb := book.String("id")
	for _, letter := range []string{"a", "b", "c"} {
		name := strings.Repeat(letter, 64) + ".png"
		key := assetObjectKey(kb, name)
		if letter == "c" {
			store.files[key] = []byte("old")
		}
		if e = s.markImageUpload(ctx, kb, name); e != nil {
			t.Fatal(e)
		}
		store.files[key] = []byte("new")
		if letter == "b" {
			content := "![](" + assetURL(kb, strings.Replace(name, ".", "\\.", 1)) + ")"
			if _, e = s.CreateUserDocument(ctx, actor, DocumentInput{KbID: kb, Title: "photo", Content: content}); e != nil {
				t.Fatal(e)
			}
		}
	}
	if e = s.cleanupImages(ctx, new(string)); e != nil {
		t.Fatal(e)
	}
	if len(store.files) != 2 || store.files[assetObjectKey(kb, strings.Repeat("a", 64)+".png")] != nil {
		t.Fatal(store.files)
	}
}

func TestStorageCleanupEncodedImages(t *testing.T) {
	pool, actor := kbTestPool(t)
	ctx := t.Context()
	store := quotaStorage{&avatarStorage{files: map[string][]byte{}}}
	s := NewService(resource.NewStore(pool), nil).WithStorage(store)
	book, err := s.CreateUserKB(ctx, actor, resource.Object{"name": "encoded"})
	if err != nil {
		t.Fatal(err)
	}
	id := book.String("id")
	used, unused := strings.Repeat("d", 64)+".png", strings.Repeat("e", 64)+".png"
	for _, name := range []string{used, unused} {
		if err := s.markImageUpload(ctx, id, name); err != nil {
			t.Fatal(err)
		}
		store.files[assetObjectKey(id, name)] = []byte("image")
	}
	content := "![](" + assetURL(id, "%64"+used[1:]) + ")"
	if _, err := s.CreateUserDocument(ctx, actor, DocumentInput{KbID: id, Title: "encoded", Content: content}); err != nil {
		t.Fatal(err)
	}
	if err := s.cleanupImages(ctx, new(string)); err != nil {
		t.Fatal(err)
	}
	if len(store.files) != 1 || store.files[assetObjectKey(id, used)] == nil {
		t.Fatal(store.files)
	}
	store.files[imageMarkerPrefix+id+"/"+unused] = []byte("pending")
	store.files[assetObjectKey(id, unused)] = []byte("pending image")
	book, err = s.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUserKB(ctx, actor, id, fmt.Sprintf("\"%v\"", book["revision"])); err != nil {
		t.Fatal(err)
	}
	if len(store.files) != 0 {
		t.Fatalf("删库后仍有图片或标记: %v", store.files)
	}
	// 模拟删库时对象存储清理失败，遗留图片和临时标记。
	store.files[assetObjectKey(id, used)] = []byte("image")
	store.files[imageMarkerPrefix+id+"/"+used] = []byte("pending")
	if err := s.cleanupImages(ctx, new(string)); err != nil {
		t.Fatal(err)
	}
	if len(store.files) != 0 {
		t.Fatal(store.files)
	}
}

func TestStorageSharedEditAfterLimitReduction(t *testing.T) {
	pool, owner := kbTestPool(t)
	ctx := t.Context()
	s := NewService(resource.NewStore(pool), nil)
	s.backfill.Store(quotaReady)
	book, err := s.CreateUserKB(ctx, owner, resource.Object{"name": "shared"})
	if err != nil {
		t.Fatal(err)
	}
	kb := book.String("id")
	editor := resource.ID()
	if _, err = pool.Exec(ctx, "INSERT INTO users(id,name,email) VALUES($1,'editor',$2)", editor, editor+"@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO resource_access_grants(resource_type,resource_id,user_id,access_level,granted_by_user_id) VALUES('kb',$1,$2,'read_write',$3)", kb, editor, owner); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("a", 1000002)
	doc, err := s.CreateUserDocument(ctx, editor, DocumentInput{KbID: kb, Title: "shared", Content: body})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO settings(key,value,schema_version,updated_by_user_id) VALUES('kb_concurrency',jsonb_build_object('learning_concurrency',1,'image_concurrency',1,'per_user_storage_limit_bytes',1000000),1,$1)", owner); err != nil {
		t.Fatal(err)
	}
	if n, e := ownerUsage(ctx, pool, editor); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	for _, actor := range []string{owner, editor} {
		_, e := s.UpdateUserDocument(ctx, actor, doc.String("id"), DocumentInput{ExpectedRevision: 1, Content: body + "x"})
		if e == nil || resource.AsError(e).Code != quotaCode || (resource.AsError(e).References != nil) != (actor == owner) {
			t.Fatalf("unexpected quota error for %s: %v", actor, e)
		}
	}
	if _, err = s.UpdateUserDocument(ctx, editor, doc.String("id"), DocumentInput{ExpectedRevision: 1, Content: body[1:]}); err != nil {
		t.Fatal(err)
	}
	if n, e := ownerUsage(ctx, pool, owner); e != nil || n != 1000001 {
		t.Fatal(n, e)
	}
	if err = s.DeleteUserDocument(ctx, owner, doc.String("id")); err != nil {
		t.Fatal(err)
	}
	if n, e := ownerUsage(ctx, pool, owner); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
