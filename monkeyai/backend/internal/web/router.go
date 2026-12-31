package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/upstream"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/logging"
	"github.com/go-chi/chi/v5"
)

type Router struct {
	router     chi.Router
	bodyLimit  int64
	decodeCode string
	mapError   func(error) *Error
}

func Routes(router chi.Router) *Router {
	return &Router{router: router, bodyLimit: 1 << 20, decodeCode: "invalid_json"}
}
func (a *Router) WithErrorMapper(mapper func(error) *Error) *Router { a.mapError = mapper; return a }

func (a *Router) WithBodyLimit(limit int64) *Router  { a.bodyLimit = limit; return a }
func (a *Router) WithDecodeCode(code string) *Router { a.decodeCode = code; return a }

type responseOptions[O any] struct {
	method string
	write  func(http.ResponseWriter, *http.Request, O) error
}

type ResponseOption[O any] func(*responseOptions[O])

// Get 支持接收 context.Context 或 *http.Request 的处理器，选项只作用于当前路由。
func (a *Router) Get[O, I any](path string, handler func(I) (O, error), options ...ResponseOption[O]) {
	a.Request(http.MethodGet, path, http.StatusOK, getHandler(handler), options...)
}

func getHandler[I, O any](handler func(I) (O, error)) func(*http.Request) (O, error) {
	switch h := any(handler).(type) {
	case func(*http.Request) (O, error):
		return h
	case func(context.Context) (O, error):
		return func(r *http.Request) (O, error) { return h(r.Context()) }
	default:
		panic("GET 处理器参数必须是 context.Context 或 *http.Request")
	}
}

func (a *Router) Post[I, O any](path string, handler func(context.Context, I) (O, error)) {
	a.Bind(http.MethodPost, path, 201, handler)
}
func (a *Router) Handle[O any](method, path string, status int, handler func(context.Context) (O, error)) {
	a.Request(method, path, status, func(r *http.Request) (O, error) {
		return handler(r.Context())
	})
}

// Request exposes query parameters and headers to handlers without a JSON body.
func (a *Router) Request[O any](method, path string, status int, handler func(*http.Request) (O, error), options ...ResponseOption[O]) {
	opts := responseOptions[O]{method: method}
	for _, option := range options {
		option(&opts)
	}
	if opts.write != nil {
		if status != http.StatusOK {
			panic("版本响应只适用于 200 状态")
		}
		a.route(method, path, handler, opts.write)
		return
	}
	a.route(method, path, handler, func(w http.ResponseWriter, r *http.Request, value O) error {
		if status == http.StatusNoContent {
			w.WriteHeader(status)
			return nil
		}
		JSON(r.Context(), w, status, value)
		return nil
	})
}

// write 只能在响应尚未开始时返回错误。
func (a *Router) route[O any](method, path string, handler func(*http.Request) (O, error), write func(http.ResponseWriter, *http.Request, O) error) {
	a.router.MethodFunc(method, path, func(w http.ResponseWriter, r *http.Request) {
		value, err := handler(r)
		if err == nil {
			err = write(w, r, value)
		}
		if err != nil {
			a.fail(w, r, err)
		}
	})
}

func (a *Router) Bind[I, O any](method, path string, status int, handler func(context.Context, I) (O, error)) {
	a.router.MethodFunc(method, path, func(w http.ResponseWriter, r *http.Request) {
		var input I
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, a.bodyLimit))
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			a.fail(w, r, Error{Status: 400, Code: a.decodeCode, Message: "请求格式无效"}.WithCause(err))
			return
		}
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 || raw[0] != '{' {
			a.fail(w, r, Reject(400, a.decodeCode, "请求必须为 JSON 对象"))
			return
		}
		strict := json.NewDecoder(bytes.NewReader(raw))
		strict.DisallowUnknownFields()
		if err := strict.Decode(&input); err != nil {
			a.fail(w, r, Error{Status: 400, Code: a.decodeCode, Message: "请求格式无效"}.WithCause(err))
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			a.fail(w, r, Reject(400, a.decodeCode, "请求只能包含一个 JSON 对象").WithCause(err))
			return
		}
		value, err := handler(r.Context(), input)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if status == http.StatusNoContent {
			w.WriteHeader(status)
			return
		}
		JSON(r.Context(), w, status, value)
	})
}
func (a *Router) fail(w http.ResponseWriter, r *http.Request, err error) {
	ctx := r.Context()
	if errors.Is(ctx.Err(), context.Canceled) && errors.Is(err, context.Canceled) {
		logging.Expected(ctx)
		return
	}
	var failure *Error
	if !errors.As(err, &failure) && a.mapError != nil {
		failure = a.mapError(err)
		if failure != nil {
			failure = failure.WithCause(err)
		}
	}
	if failure == nil {
		failure = Internal("resource_error").WithReferences(nil).WithCause(err)
	}
	if failure.Status < http.StatusInternalServerError {
		logging.Expected(ctx)
	} else if failure.Cause != nil && !logging.IsExpected(ctx) {
		cause := Cause(failure)
		logger := logging.FromContext(ctx).With("error", upstream.LogCause(cause), "event", "web.handler.failed")
		var state interface{ SQLState() string }
		if errors.As(cause, &state) {
			logger = logger.With("sqlstate", state.SQLState())
		}
		logger.ErrorContext(ctx, "执行接口处理器失败")
	}
	body := Body(ctx, failure.Code, failure.Message)
	if failure.referencesSet || failure.References != nil {
		body["references"] = failure.References
	}
	JSON(ctx, w, failure.Status, map[string]any{"error": body})
}
