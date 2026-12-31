package model

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"

	"github.com/go-chi/chi/v5"
)

type unavailableModels struct{ repositoryStub }

func (*unavailableModels) ListAvailable(context.Context, string) ([]Model, error) {
	return nil, ErrNotFound
}

func TestAgentModelConditionalRequests(t *testing.T) {
	router := chi.NewRouter()
	NewService(&repositoryStub{}).RegisterAgent(router)
	missing := chi.NewRouter()
	NewService(&unavailableModels{}).RegisterAgent(missing)
	for _, path := range []string{"/models", "/models?kind=asr", "/models/tags"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("If-None-Match", "*")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") == "" {
			t.Fatalf("%s 条件请求未命中：%d", path, w.Code)
		}
		w = httptest.NewRecorder()
		missing.ServeHTTP(w, r)
		var body struct {
			Error resource.Object `json:"error"`
		}
		if w.Code != 404 || w.Header().Get("ETag") != "" || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Error.String("code") != "not_found" {
			t.Fatalf("%s 未命中错误不符：%d", path, w.Code)
		}
		if v, ok := body.Error["references"]; !ok || v != nil {
			t.Fatal("资源错误应保留空引用")
		}
	}
}

func TestAgentModelsEndpoint(t *testing.T) {
	repo := &repositoryStub{models: []Model{{
		ID: "model-1", ModelID: "upstream-name", DisplayName: "模型", Protocol: ProtocolOpenAIResponses,
		BaseURL: "https://upstream.example.com/v1", APIKey: "upstream-secret",
		OwnerUserID: "owner", User: resource.User{ID: "owner", Name: "用户", Email: "owner@example.com"},
	}}}
	router := chi.NewRouter()
	NewService(repo).WithGatewayURL("https://monkeyai.example.com/v1/").RegisterAgent(router)
	read := func(match string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/models", nil)
		r.Header.Set("If-None-Match", match)
		router.ServeHTTP(w, r)
		return w
	}
	first := read("")
	var body struct {
		Models  []AgentModel `json:"models"`
		Gateway struct {
			BaseURL        string `json:"base_url"`
			Authentication string `json:"authentication"`
		} `json:"model_gateway"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if first.Code != http.StatusOK || len(body.Models) != 1 || body.Models[0].ID != "model-1" || body.Models[0].Model != "upstream-name@model-1" || body.Gateway.BaseURL != "https://monkeyai.example.com/v1" || body.Gateway.Authentication != "api_key" {
		t.Fatalf("模型目录无效: %d %s", first.Code, first.Body.String())
	}
	for _, key := range []string{"upstream-secret", "https://upstream.example.com/v1", `"owner_user_id"`, `"settings"`, `"rules"`, `"skills"`, `"experts"`, `"connectors"`} {
		if strings.Contains(first.Body.String(), key) {
			t.Fatalf("模型目录包含无关数据: %s", first.Body.String())
		}
	}
	etag := first.Header().Get("ETag")
	if etag == "" || read(etag).Code != http.StatusNotModified {
		t.Fatal("模型目录未命中缓存")
	}
	if body.Models[0].User != repo.models[0].User {
		t.Fatal("模型目录缺少用户基本信息")
	}
	repo.models[0].User.Name = "新名字"
	repo.models[0].User.Email = "updated@example.com"
	changed := read(etag)
	if changed.Code != http.StatusOK || !strings.Contains(changed.Body.String(), "updated@example.com") || changed.Header().Get("ETag") == etag {
		t.Fatal("用户资料变化未更新目录和版本")
	}
	repo.models = nil
	removed := read(etag)
	if removed.Code != http.StatusOK || removed.Header().Get("ETag") == etag || !strings.Contains(removed.Body.String(), `"models":[]`) {
		t.Fatalf("模型删除后目录未更新: %d %s", removed.Code, removed.Body.String())
	}
}
