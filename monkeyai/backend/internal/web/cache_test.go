package web

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestWriteCacheOptions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		opt    ResponseOption[map[string]any]
	}{
		{"写请求不能协商 304", 200, WithETag()},
		{"无正文不能改成 200", 204, WithRevision()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("注册时应拒绝不兼容的响应选项")
				}
			}()
			Routes(chi.NewRouter()).Request(http.MethodPatch, "/book", tc.status, func(*http.Request) (map[string]any, error) { return nil, nil }, tc.opt)
		})
	}
}

func TestPatchRevision(t *testing.T) {
	router := chi.NewRouter()
	Routes(router).Request(http.MethodPatch, "/book", http.StatusOK, func(r *http.Request) (map[string]any, error) {
		if r.URL.Query().Has("bad") {
			return map[string]any{"revision": 9, "bad": func() {}}, nil
		}
		return map[string]any{"revision": 8}, nil
	}, WithRevision())
	for _, path := range []string{"/book", "/book?bad"} {
		req := httptest.NewRequest(http.MethodPatch, path, nil)
		req.Header.Set("If-None-Match", "*")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if path == "/book" {
			if w.Code != 200 || w.Header().Get("ETag") != `"8"` || w.Body.String() != `{"revision":8}`+"\n" {
				t.Fatal("启停响应未保留修订号协议")
			}
		} else if w.Code != 500 || w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "" {
			t.Fatal("编码失败不应写入成功头")
		}
	}
}

func TestRevisionETag(t *testing.T) {
	for _, tc := range []struct {
		name        string
		data        map[string]any
		etag, cache string
	}{
		{"已发布", map[string]any{"revision": float64(7)}, `"7"`, "private, no-cache"},
		{"更新中", map[string]any{"revision": 7, "review_status": "pending"}, `"7"`, "private, no-store"},
		{"已驳回", map[string]any{"revision": 7, "review_status": "rejected"}, `"7"`, "private, no-store"},
		{"未发布", map[string]any{"review_status": "pending"}, "", "private, no-store"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := chi.NewRouter()
			Routes(router).Get("/book", func(context.Context) (map[string]any, error) { return tc.data, nil }, WithRevision())
			req := httptest.NewRequest("GET", "/book", nil)
			req.Header.Set("If-None-Match", "*")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			want, _ := json.Marshal(tc.data)
			if w.Code != 200 || w.Header().Get("ETag") != tc.etag || w.Header().Get("Cache-Control") != tc.cache || w.Body.String() != string(want)+"\n" {
				t.Fatal("修订号只用于并发编辑，不能改变响应体或触发 304")
			}
		})
	}
}

func TestGetWithETag(t *testing.T) {
	router := chi.NewRouter()
	value := map[string]any{"rules": []string{"rule-1"}}
	calls := 0
	Routes(router).Get("/rules", func(r *http.Request) (map[string]any, error) {
		calls++
		if r.URL.Query().Get("q") != "one" {
			t.Fatal("查询参数丢失")
		}
		return value, nil
	}, WithETag())
	read := func(matches ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/rules?q=one", nil)
		for _, match := range matches {
			r.Header.Add("If-None-Match", match)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	first := read()
	version := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(`{"rules":["rule-1"]}`)))
	etag := `"` + version + `"`
	if first.Code != 200 || first.Body.String() != `{"rules":["rule-1"],"version":"`+version+`"}` || first.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatal("版本或响应编码与原协议不符")
	}
	if first.Header().Get("ETag") != etag || first.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatal("缓存头无效")
	}
	matches := [][]string{{etag}, {"W/" + etag}, {`"other", W/` + etag}, {`"other"`, etag}, {"*"}}
	for _, match := range matches {
		w := read(match...)
		if w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != etag || w.Header().Get("Cache-Control") != "private, no-cache" {
			t.Errorf("未正确命中缓存：%v，状态码 %d", match, w.Code)
		}
	}
	if calls != 1+len(matches) {
		t.Fatal("条件请求不能跳过业务处理或重复查询")
	}
	value["rules"] = []string{}
	if w := read(etag); w.Code != 200 || w.Header().Get("ETag") == etag || w.Header().Get("ETag") == "" {
		t.Fatal("删除资源后缓存未失效")
	}
	if _, ok := value["version"]; ok {
		t.Fatal("写响应修改了业务数据")
	}
}

type countedJSON struct{ calls, failAt int }

func (c *countedJSON) MarshalJSON() ([]byte, error) {
	c.calls++
	if c.calls == c.failAt {
		return nil, errors.New("编码失败")
	}
	return []byte(`"value"`), nil
}

func TestGetWithETagEncoding(t *testing.T) {
	router := chi.NewRouter()
	value := new(countedJSON)
	Routes(router).Get("/list", func(r *http.Request) (map[string]any, error) {
		if r.URL.Query().Has("denied") {
			return map[string]any{"data": value}, Reject(403, "forbidden", "禁止访问")
		}
		return map[string]any{"data": value}, nil
	}, WithETag())
	read := func(path, match string) *httptest.ResponseRecorder {
		value.calls = 0
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("If-None-Match", match)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	first := read("/list", "")
	if first.Code != 200 || value.calls != 2 {
		t.Fatalf("普通响应编码次数 = %d", value.calls)
	}
	if w := read("/list", first.Header().Get("ETag")); w.Code != 304 || value.calls != 1 || w.Body.Len() != 0 {
		t.Fatalf("命中后不应再次编码：状态码 %d，编码次数 %d", w.Code, value.calls)
	}
	for _, tc := range []struct {
		path, match, code string
		status, calls     int
	}{
		{"/list?denied", "*", "forbidden", 403, 0},
		{"/list", "*", "resource_error", 500, 1},
		{"/list", "", "resource_error", 500, 2},
	} {
		value.failAt = tc.calls
		w := read(tc.path, tc.match)
		var body struct {
			Error Error `json:"error"`
		}
		if w.Code != tc.status || value.calls != tc.calls || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Error.Code != tc.code {
			t.Errorf("业务或编码错误未按统一协议写出一次：状态码 %d，编码次数 %d", w.Code, value.calls)
		}
		if w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "" {
			t.Error("失败响应不应带成功缓存头")
		}
	}
}

func TestGetWithETagIsRouteLocal(t *testing.T) {
	router := chi.NewRouter()
	api := Routes(router)
	data := map[string]any{"ok": true}
	list := func(*http.Request) (map[string]any, error) { return data, nil }
	plain := func(context.Context) (map[string]any, error) { return data, nil }
	api.Get("/list", list, WithETag())
	api.Get("/plain", plain)
	api.Get("/other", list)
	api.Get("/versioned", plain, WithETag())
	api.Request(http.MethodPut, "/list", 200, func(*http.Request) (map[string]any, error) { return data, nil })
	for _, path := range []string{"/list", "/versioned"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("If-None-Match", "*")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 304 || w.Header().Get("ETag") == "" || w.Body.Len() != 0 {
			t.Errorf("%s 未按选项处理条件请求", path)
		}
	}
	for _, r := range []*http.Request{httptest.NewRequest("GET", "/plain", nil), httptest.NewRequest("GET", "/other", nil), httptest.NewRequest("PUT", "/list", nil)} {
		r.Header.Set("If-None-Match", "*")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.String() != `{"ok":true}`+"\n" || w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "" {
			t.Errorf("普通 %s 响应受到缓存路由影响", r.Method)
		}
	}
}

type brokenWriter struct {
	http.ResponseWriter
	writes int
}

func (w *brokenWriter) Write([]byte) (int, error) {
	w.writes++
	return 0, errors.New("连接已关闭")
}

func TestGetWithETagWriteFailure(t *testing.T) {
	router := chi.NewRouter()
	Routes(router).Get("/rules", func(*http.Request) (map[string]any, error) { return map[string]any{"rules": []string{}}, nil }, WithETag())
	w := &brokenWriter{ResponseWriter: httptest.NewRecorder()}
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/rules", nil))
	if w.writes != 1 {
		t.Fatalf("写入失败后不应再次响应，写入次数 %d", w.writes)
	}
}
