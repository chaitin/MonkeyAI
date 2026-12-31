package kb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/logging"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDocumentHTTPFailures(t *testing.T) {
	const secret = "only-for-test"
	for _, tc := range []struct {
		name   string
		cause  error
		status int
		code   string
	}{
		{"未命中", pgx.ErrNoRows, 404, "not_found"},
		{"唯一约束", &pgconn.PgError{Code: "23505", Message: "unique"}, 409, "name_conflict"},
		{"外键", &pgconn.PgError{Code: "23503", Message: "foreign key"}, 400, "invalid_reference"},
		{"无效标识", &pgconn.PgError{Code: "22P02", Message: "invalid id"}, 400, "invalid_reference"},
		{"检查约束", &pgconn.PgError{Code: "23514", Message: "check"}, 400, "invalid_reference"},
		{"其他故障", &pgconn.PgError{Code: "08006", Message: "unavailable token=" + secret}, 500, "resource_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cause := fmt.Errorf("读写失败: %w", tc.cause)
			s := NewService(resource.NewStore(nil), nil)
			s.cases = s.newUseCases(policy{store: failedDetailStore{cause}})
			if _, err := s.cases.UpdateDocument(t.Context(), updateInput{}); !errors.Is(err, tc.cause) || web.Cause(err) != cause {
				t.Fatal("用例未保留原始错误链")
			}
			var logs bytes.Buffer
			router := chi.NewRouter()
			router.Use(web.New(logging.New(&logs, slog.LevelWarn)).Middleware)
			s.RegisterAgent(router)
			r := httptest.NewRequest(http.MethodPut, "/kb/"+resource.ID()+"/documents/"+resource.ID(), strings.NewReader(`{"content":"仅测试正文"}`))
			r.Header.Set("Accept-Language", "en-US")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			var response struct {
				Error resource.Object `json:"error"`
			}
			if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Error.String("code") != tc.code {
				t.Fatalf("错误映射不符：%d", w.Code)
			}
			if ref, ok := response.Error["references"]; !ok || ref != nil {
				t.Fatal("缺少显式的空引用字段")
			}
			if msg := response.Error.String("message"); !strings.Contains(msg, "[trace_id: ") || strings.ContainsFunc(msg, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				t.Fatal("未按请求语言翻译")
			}
			if strings.Contains(logs.String(), "仅测试正文") || strings.Contains(w.Body.String(), "读写失败") {
				t.Fatal("错误泄漏请求或诊断")
			}
			if tc.status == 500 && !strings.Contains(logs.String(), `"sqlstate":"08006"`) {
				t.Fatal("服务端失败缺少 SQLSTATE")
			}
			assertDetailLog(t, w, &logs, strings.ReplaceAll(cause.Error(), secret, "[REDACTED]"), secret)
		})
	}
}

func TestListHTTPFailure(t *testing.T) {
	s := NewService(resource.NewStore(nil), nil)
	s.cases.List = func(context.Context, listInput) (resource.Object, error) {
		return nil, resource.Conflict.WithReferences(resource.Object{"revision": 7})
	}
	router := chi.NewRouter()
	s.RegisterAgent(router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/kb", nil))
	if w.Code != 412 || !strings.Contains(w.Body.String(), `"references":{"revision":7}`) || w.Header().Get("ETag") != "" {
		t.Fatal("业务错误的引用或缓存语义发生变化")
	}
	s.cases.List = func(context.Context, listInput) (resource.Object, error) {
		return resource.Object{"invalid": func() {}}, nil
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/kb", nil))
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"references":null`) || !strings.Contains(w.Body.String(), `"code":"resource_error"`) || w.Header().Get("ETag") != "" {
		t.Fatal("缓存结果编码失败时应返回原资源错误协议")
	}
	s.cases.List = func(context.Context, listInput) (resource.Object, error) { return nil, context.Canceled }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/kb", nil))
	if w.Body.Len() != 0 || w.Header().Get("Content-Type") != "" {
		t.Fatal("请求取消后不应再写错误响应")
	}
}
