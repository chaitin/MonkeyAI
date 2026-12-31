package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web/internal/i18n"
)

type Error struct {
	Status        int    `json:"-"`
	Code          string `json:"code"`
	Message       string `json:"-"`
	References    any    `json:"-"`
	Cause         error  `json:"-"`
	referencesSet bool
}

// Cause 跳过用于客户端响应的错误，保留底层错误自身的包装和分类。
func Cause(err error) error {
	for {
		failure, ok := errors.AsType[*Error](err)
		if !ok || failure.Cause == nil {
			return err
		}
		err = failure.Cause
	}
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return i18n.Text(context.Background(), e.Code, "")
}
func (e *Error) Unwrap() error        { return e.Cause }
func (e *Error) LogValue() slog.Value { return slog.StringValue(Cause(e).Error()) }

// 按值复制，避免并发请求改写共享的错误模板。
func (e Error) WithCause(cause error) *Error {
	if cause != nil {
		e.Cause = cause
	}
	return &e
}

// 显式传 nil 表示协议要求返回 references: null，未设置时省略此字段。
func (e Error) WithReferences(references any) *Error {
	e.References, e.referencesSet = references, true
	return &e
}

// Reject 表示业务拒绝，没有下层异常时不构造 Cause。
func Reject(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func BadRequest(code string) *Error { return Reject(http.StatusBadRequest, code, "") }
func Internal(code string) *Error   { return Reject(http.StatusInternalServerError, code, "") }
