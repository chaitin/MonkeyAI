package kb

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"

	"github.com/go-chi/chi/v5"
)

func (s *Service) RegisterAgent(r chi.Router) {
	if s.cases.List == nil || s.cases.GetEdit == nil || s.cases.SaveMember == nil || s.cases.GetDocument == nil || s.cases.UpdateDocument == nil {
		panic("成员知识库用例未注册")
	}
	s.registerFileImports(r, false)
	s.registerPersonalGrants(r)
	if s.storage != nil {
		r.Get("/kb/{id}/avatar", func(w http.ResponseWriter, req *http.Request) { s.serveAvatar(w, req, false) })
	}
	r.Post("/kb/{id}/images/upload", func(w http.ResponseWriter, r *http.Request) { s.uploadContentImage(w, r, false) })

	r.Post("/kb/documents/restudy", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			KbID string   `json:"kb_id"`
			IDs  []string `json:"ids"`
		}
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		user, _ := identity.UserFromContext(r.Context())
		result, err := s.restudyDocuments(r.Context(), strings.TrimSpace(input.KbID), input.IDs, user.ID)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusAccepted, result)
	})

	api := web.Routes(r)
	api.Get("/kb", s.listMember, web.WithETag())
	api.Get("/kb/tags", s.listTags, web.WithETag())

	r.Post("/kb", func(w http.ResponseWriter, r *http.Request) {
		input, avatar, err := parseKbForm(w, r)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		user, _ := identity.UserFromContext(r.Context())
		item, err := s.saveUserWithAvatar(r.Context(), user.ID, "", "", input, avatar)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		if resource.Pending(item) {
			resource.JSON(r.Context(), w, http.StatusAccepted, item)
			return
		}
		out := publicKBDetail(item, user.ID)
		resource.ETag(w, out)
		resource.JSON(r.Context(), w, http.StatusCreated, out)
	})

	r.Post("/kb/search", func(w http.ResponseWriter, r *http.Request) {
		var input SearchInput
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		user, _ := identity.UserFromContext(r.Context())
		response, err := s.SearchLearnedWithResponse(r.Context(), user.ID, input)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusOK, response)
	})

	api.Get("/kb/{id}", func(ctx context.Context) (map[string]any, error) {
		user, _ := identity.UserFromContext(ctx)
		return s.cases.GetEdit(ctx, detailInput{actor: user.ID, id: strings.TrimSpace(chi.URLParamFromCtx(ctx, "id"))})
	}, web.WithRevision())

	r.Put("/kb/{id}", func(w http.ResponseWriter, r *http.Request) {
		input, avatar, err := parseKbForm(w, r)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		user, _ := identity.UserFromContext(r.Context())
		item, err := s.saveUserWithAvatar(r.Context(), user.ID, chi.URLParam(r, "id"), r.Header.Get("If-Match"), input, avatar)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		if resource.Pending(item) {
			resource.JSON(r.Context(), w, http.StatusAccepted, item)
			return
		}
		out := publicKBDetail(item, user.ID)
		resource.ETag(w, out)
		resource.JSON(r.Context(), w, http.StatusOK, out)
	})

	r.Delete("/kb/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, _ := identity.UserFromContext(r.Context())
		if err := s.DeleteUserKB(r.Context(), user.ID, chi.URLParam(r, "id"), r.Header.Get("If-Match")); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	r.Get("/kb/{id}/documents", func(w http.ResponseWriter, r *http.Request) {
		page, size, err := resource.PageParams(r)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		user, _ := identity.UserFromContext(r.Context())
		result, err := s.ListAccessibleDocuments(r.Context(), user.ID, chi.URLParam(r, "id"), DocumentListFilter{
			Query:      r.URL.Query().Get("q"),
			Status:     r.URL.Query().Get("status"),
			SourceType: r.URL.Query().Get("source_type"),
			Page:       page,
			PageSize:   size,
		})
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusOK, result)
	})

	r.Post("/kb/{id}/documents/delete", func(w http.ResponseWriter, r *http.Request) {
		user, _ := identity.UserFromContext(r.Context())
		var input DocumentOperationInput
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		result, err := s.operateDocuments(r.Context(), strings.TrimSpace(chi.URLParam(r, "id")), "delete", input, user.ID)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusOK, result)
	})

	r.Post("/kb/{id}/documents/move", func(w http.ResponseWriter, r *http.Request) {
		user, _ := identity.UserFromContext(r.Context())
		var input DocumentOperationInput
		if err := resource.Decode(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		result, err := s.operateDocuments(r.Context(), strings.TrimSpace(chi.URLParam(r, "id")), "move", input, user.ID)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusOK, result)
	})

	r.Post("/kb/{id}/documents", func(w http.ResponseWriter, r *http.Request) {
		var input DocumentInput
		if err := decodeDocumentRequest(w, r, &input); err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		input.KbID = strings.TrimSpace(chi.URLParam(r, "id"))
		user, _ := identity.UserFromContext(r.Context())
		item, err := s.CreateUserDocument(r.Context(), user.ID, input)
		if err != nil {
			resource.Fail(r.Context(), w, err)
			return
		}
		resource.JSON(r.Context(), w, http.StatusAccepted, s.agentDocument(item))
	})

	api.Get("/kb/{id}/documents/{documentId}", func(ctx context.Context) (resource.Object, error) {
		user, _ := identity.UserFromContext(ctx)
		return s.cases.GetDocument(ctx, documentInput{
			actor: user.ID, kbID: chi.URLParamFromCtx(ctx, "id"), docID: chi.URLParamFromCtx(ctx, "documentId"),
		})
	})

	api.Request(http.MethodPut, "/kb/{id}/documents/{documentId}", http.StatusAccepted, func(r *http.Request) (resource.Object, error) {
		user, _ := identity.UserFromContext(r.Context())
		var input DocumentInput
		if err := decodeDocumentRequest(nil, r, &input); err != nil {
			return nil, err
		}
		if match := r.Header.Get("If-Match"); match != "" {
			revision, err := strconv.ParseInt(strings.Trim(match, "\""), 10, 64)
			if err != nil || revision <= 0 {
				return nil, resource.Invalid("文档版本无效").WithCause(err)
			}
			input.ExpectedRevision = revision
		}
		input.KbID = chi.URLParam(r, "id")
		item, err := s.cases.UpdateDocument(r.Context(), updateInput{actor: user.ID, id: chi.URLParam(r, "documentId"), changes: input})
		if err != nil {
			return nil, err
		}
		return s.agentDocument(item), nil
	})
}

func (s *Service) listMember(r *http.Request) (map[string]any, error) {
	page, size, err := resource.PageParams(r)
	if err != nil {
		return nil, err
	}
	filter, err := resource.ParseCatalogFilter(r)
	if err != nil {
		return nil, err
	}
	user, _ := identity.UserFromContext(r.Context())
	return s.cases.List(r.Context(), listInput{
		actor: user.ID, filter: filter, tags: resource.QueryTagIDs(r),
		page: page, size: size, drafts: true,
	})
}

func (s *Service) listTags(r *http.Request) (map[string]any, error) {
	user, _ := identity.UserFromContext(r.Context())
	items, err := s.listAccessible(r.Context(), user.ID, resource.CatalogFilter{})
	if err != nil {
		return nil, err
	}
	return map[string]any{"tags": resource.CollectTags(items)}, nil
}
