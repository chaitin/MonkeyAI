package kb

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"

	"github.com/go-chi/chi/v5"
)

func (s *Service) RegisterAdmin(r chi.Router) {
	if s.cases.ListAdmin == nil || s.cases.GetAdmin == nil || s.cases.SaveAdmin == nil || s.cases.SetEnabled == nil || s.cases.Delete == nil ||
		s.cases.GetAdminDocument == nil || s.cases.UpdateAdminDocument == nil {
		panic("管理端知识库用例未注册")
	}
	s.registerModelConfig(r)
	s.registerConcurrencyConfig(r)
	api := web.Routes(r)
	api.Get("/kb", s.listAdmin)
	api.Get("/kb/{id}", func(ctx context.Context) (map[string]any, error) {
		return s.cases.GetAdmin(ctx, chi.URLParamFromCtx(ctx, "id"))
	}, web.WithRevision())
	api.Request(http.MethodPatch, "/kb/{id}/enabled", http.StatusOK, s.setAdminEnabled, web.WithRevision())
	api.Request(http.MethodDelete, "/kb/{id}", http.StatusNoContent, func(r *http.Request) (struct{}, error) {
		err := s.Delete(r.Context(), adminID(r.Context()), chi.URLParam(r, "id"), r.Header.Get("If-Match"))
		return struct{}{}, adminWriteError(err)
	})
	api.Request(http.MethodPost, "/kb", http.StatusOK, s.saveAdmin, web.WithRevision())
	api.Request(http.MethodPut, "/kb/{id}", http.StatusOK, s.saveAdmin, web.WithRevision())
	if s.storage != nil {
		r.Get("/kb/{id}/avatar", func(w http.ResponseWriter, req *http.Request) { s.serveAvatar(w, req, true) })
	}

	// Admins may restart learning for both system and personal documents.
	r.Post("/kb/{id}/documents/restudy", func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.Get(r.Context(), chi.URLParam(r, "id")); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		var input struct {
			IDs []string `json:"ids"`
		}
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		result, err := s.RestudyDocuments(r.Context(), chi.URLParam(r, "id"), input.IDs)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusAccepted, result)
	})

	// Other admin write routes keep personal knowledge bases read-only.
	r = r.With(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead && chi.URLParam(r, "id") != "" {
				item, err := s.Get(r.Context(), chi.URLParam(r, "id"))
				if err == nil && item.String("ownership_type") != "system" {
					err = resource.Invalid("个人知识库在管理端仅支持读取")
				}
				if err != nil {
					resource.Fail(r.Context(), w, err)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	})

	s.registerFileImports(r, true)
	r.Post("/kb/{id}/images/upload", func(w http.ResponseWriter, r *http.Request) { s.uploadContentImage(w, r, true) })

	r.Get("/kb/{id}/documents", func(w http.ResponseWriter, r *http.Request) {
		kbID := strings.TrimSpace(chi.URLParam(r, "id"))
		if _, err := s.Get(r.Context(), kbID); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		items, err := s.ListDocuments(r.Context(), kbID)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusOK, resource.Object{"items": publicDocumentTree(items)})
	})

	r.Post("/kb/{id}/documents/delete", func(w http.ResponseWriter, r *http.Request) {
		var input DocumentOperationInput
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		result, err := s.operateDocuments(r.Context(), strings.TrimSpace(chi.URLParam(r, "id")), "delete", input, "")
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusOK, result)
	})

	r.Post("/kb/{id}/documents/move", func(w http.ResponseWriter, r *http.Request) {
		var input DocumentOperationInput
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		result, err := s.operateDocuments(r.Context(), strings.TrimSpace(chi.URLParam(r, "id")), "move", input, "")
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusOK, result)
	})

	r.Post("/kb/{id}/documents", func(w http.ResponseWriter, r *http.Request) {
		kbID := strings.TrimSpace(chi.URLParam(r, "id"))
		if _, err := s.Get(r.Context(), kbID); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		var input DocumentInput
		if err := decodeDocumentRequest(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		input.KbID = kbID
		user, _ := identity.UserFromContext(r.Context())
		item, err := s.CreateDocument(r.Context(), user.ID, input)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusAccepted, publicDocument(item))
	})

	api = web.Routes(r)
	api.Request(http.MethodPut, "/kb/{id}/documents/{documentId}", http.StatusAccepted, func(r *http.Request) (resource.Object, error) {
		var input DocumentInput
		if err := decodeDocumentRequest(nil, r, &input); err != nil {
			return nil, err
		}
		input.KbID = chi.URLParam(r, "id")
		item, err := s.cases.UpdateAdminDocument(r.Context(), updateInput{id: chi.URLParam(r, "documentId"), changes: input})
		if err != nil {
			return nil, err
		}
		return publicDocument(item), nil
	})

	api.Get("/kb/{id}/documents/{documentId}", func(ctx context.Context) (resource.Object, error) {
		return s.cases.GetAdminDocument(ctx, documentInput{
			kbID: chi.URLParamFromCtx(ctx, "id"), docID: chi.URLParamFromCtx(ctx, "documentId"),
		})
	})

	r.Get("/kb/{id}/documents/{documentId}/chunks", func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.documentInKB(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "documentId")); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		items, err := s.ListChunks(r.Context(), chi.URLParam(r, "documentId"))
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusOK, resource.Object{"items": items})
	})

	r.Post("/kb/{id}/embedding-model/switch", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			ModelID          string          `json:"model_id"`
			EmbeddingModelID json.RawMessage `json:"embedding_model_id"`
		}
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		modelID := input.ModelID
		if input.EmbeddingModelID != nil {
			if strings.TrimSpace(string(input.EmbeddingModelID)) == "null" {
				modelID = ""
			} else if err := json.Unmarshal(input.EmbeddingModelID, &modelID); err != nil {
				resource.Fail(r.Context(), w, resource.Invalid("embedding_model_id 必须为字符串或 null").WithCause(err))
				return
			}
		}
		item, err := s.SwitchEmbeddingModel(r.Context(), chi.URLParam(r, "id"), modelID, r.Header.Get("If-Match"))
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusOK, item)
	})

	r.Post("/kb/{id}/index/rebuild", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Operation string `json:"operation"`
			ModelID   string `json:"model_id"`
		}
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		item, err := s.RebuildIndex(r.Context(), chi.URLParam(r, "id"), input.Operation, input.ModelID, r.Header.Get("If-Match"))
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusAccepted, item)
	})

	r.Post("/kb/search", func(w http.ResponseWriter, r *http.Request) {
		var input SearchInput
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		user, _ := identity.UserFromContext(r.Context())
		response, err := s.SearchWithResponse(r.Context(), user.ID, input)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		for _, item := range response.Items {
			if meta, ok := item["image"].(resource.Object); ok {
				for _, key := range []string{"preview_url", "download_url"} {
					meta[key] = strings.Replace(meta.String(key), "/api/v1/", "/api/admin/v1/", 1)
				}
			}
		}
		resource.JSON(r.Context(), w, http.StatusOK, response)
	})
}

func (s *Service) saveAdmin(r *http.Request) (map[string]any, error) {
	actor := adminID(r.Context())
	if actor == "" {
		return nil, resource.NotFound
	}
	in, avatar, err := parseKbForm(nil, r)
	if err != nil {
		return nil, adminWriteError(err)
	}
	item, err := s.saveWithAvatar(r.Context(), actor, chi.URLParam(r, "id"), r.Header.Get("If-Match"), in, avatar)
	return item, adminWriteError(err)
}

func (s *Service) setAdminEnabled(r *http.Request) (map[string]any, error) {
	var in resource.Object
	if err := resource.Decode(nil, r, &in); err != nil {
		return nil, err
	}
	enabled, ok := in["enabled"].(bool)
	if !ok {
		return nil, resource.Invalid("enabled 必须为布尔值")
	}
	item, err := s.SetEnabled(r.Context(), adminID(r.Context()), chi.URLParam(r, "id"), r.Header.Get("If-Match"), enabled)
	return item, adminWriteError(err)
}

func adminWriteError(err error) error {
	if err == nil {
		return nil
	}
	failure := resource.AsError(err)
	return failure.WithReferences(failure.References)
}

func (s *Service) listAdmin(r *http.Request) (resource.Object, error) {
	params := r.URL.Query()
	f := kbstore.ResourceFilter{
		Ownership: params.Get("ownership_type"), Search: params.Get("q"),
		Cursor: params.Get("cursor"), TagIDs: resource.QueryTagIDs(r), Limit: 200,
	}
	if raw := params.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			slog.With("error", err, "module", "kb").WarnContext(r.Context(), "解析知识库分页参数失败")
			return nil, resource.Invalid("limit 必须在 1—500 之间").WithCause(err)
		}
		f.Limit = n
	}
	if f.Ownership != "" && f.Ownership != "system" && f.Ownership != "user" {
		return nil, resource.Invalid("所有权类型无效")
	}
	enabled, ok := resource.QueryEnabled(params)
	if !ok {
		return nil, resource.Invalid("enabled 必须为布尔值")
	}
	f.Enabled = enabled
	return s.cases.ListAdmin(r.Context(), f)
}

func (s *Service) documentInKB(ctx context.Context, kbID, documentID string) (resource.Object, error) {
	if err := checkDocumentKB(ctx, kbID); err != nil {
		return nil, err
	}
	node, err := readNode(ctx, pgkb.Read(s.store.Pool), kbID, documentID)
	return node, documentLookupError(ctx, err)
}
