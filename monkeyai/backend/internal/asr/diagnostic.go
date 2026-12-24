package asr

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/model"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/upstream"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/logging"
)

func failureLogger(ctx context.Context, t model.ASRTarget, stage string) *slog.Logger {
	return logging.FromContext(ctx).With("event", "upstream.failed", "module", "asr",
		"provider", t.Provider, "model_id", t.ModelID, "stage", stage)
}

func secrets(t model.ASRTarget) []string {
	values := []string{t.APIKey, t.AppKey, t.AccessKey, t.ProxyURL}
	if proxy, err := url.Parse(t.ProxyURL); err == nil && proxy.User != nil {
		password, _ := proxy.User.Password()
		values = append(values, password)
	}
	return values
}

func logTransport(ctx context.Context, t model.ASRTarget, stage string, err error) {
	failureLogger(ctx, t, stage).LogAttrs(ctx, slog.LevelWarn, "语音上游请求失败", upstream.TransportAttrs(err, secrets(t)...)...)
}

func (a *realtime) logEvent(ctx context.Context, stage string, data []byte, err error) error {
	keys := secrets(a.target)
	var attrs []slog.Attr
	if failure, ok := err.(*volcError); ok {
		body, decodeErr := volcBody(failure.compression, failure.body)
		if decodeErr != nil {
			attrs = upstream.TransportAttrs(decodeErr, keys...)
		} else {
			attrs = errorBodyAttrs(body, keys...)
		}
		attrs = append(attrs, slog.String("upstream_error_code", strconv.FormatUint(uint64(failure.code), 10)))
		err = failure.Unwrap()
	} else if len(data) != 0 && a.target.Provider != model.ProviderVolcengine {
		attrs = businessAttrs(data, keys...)
	}
	failureLogger(ctx, a.target, stage).With("error", err).LogAttrs(ctx, slog.LevelWarn, "语音上游返回异常事件", attrs...)
	return err
}

// 非成功响应也可能带有回显的输入或转写，此时只保留错误字段。
func errorBodyAttrs(body []byte, keys ...string) []slog.Attr {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) == nil {
		for key := range fields {
			switch strings.ToLower(key) {
			case "audio", "input", "output", "payload", "result", "text", "transcript", "transcripts", "transcription_url", "file_urls":
				return businessAttrs(body, keys...)
			}
		}
	}
	return upstream.BodyAttrs(body, keys...)
}

// 百炼实时错误在 header，异步错误在 output 或对应子任务中。
func businessAttrs(data []byte, keys ...string) []slog.Attr {
	attrs := upstream.BusinessAttrs(data, keys...)
	var envelope struct {
		Header json.RawMessage
		Output json.RawMessage
	}
	if json.Unmarshal(data, &envelope) != nil {
		return attrs
	}
	if len(envelope.Header) != 0 {
		attrs = append(attrs, upstream.BusinessAttrs(envelope.Header, keys...)...)
	}
	if len(envelope.Output) != 0 {
		attrs = append(attrs, upstream.BusinessAttrs(envelope.Output, keys...)...)
		var output struct {
			Results []json.RawMessage
		}
		if json.Unmarshal(envelope.Output, &output) == nil {
			if len(output.Results) > 0 {
				attrs = append(attrs, upstream.BusinessAttrs(output.Results[0], keys...)...)
			}
		}
	}
	return attrs
}

func logHTTPFailure(ctx context.Context, t model.ASRTarget, stage, method, endpoint string, resp *http.Response, err error, private ...string) {
	logger := failureLogger(ctx, t, stage)
	if !logger.Enabled(ctx, slog.LevelWarn) {
		return
	}
	keys := append(secrets(t), private...)
	logger = logger.With("upstream_method", method)
	if u, parseErr := url.Parse(endpoint); parseErr == nil {
		logger = logger.With("upstream_host", u.Host)
		if stage != "download" {
			logger = logger.With("upstream_path", u.EscapedPath())
		}
	}
	if stage == "download" {
		// 结果链接可能在路径或查询参数中携带临时凭证。
		keys = append(keys, endpoint)
	}
	attrs := upstream.TransportAttrs(err, keys...)
	if resp != nil {
		if resp.Body != nil && resp.StatusCode/100 != 2 {
			attrs = append(attrs, upstream.Response(ctx, resp, errorBodyAttrs, keys...))
			// websocket.Dial 对握手失败只返回正文的前 1024 字节。
			if stage == "handshake" && resp.ContentLength > 1024 {
				attrs = append(attrs, slog.Bool("upstream_body_truncated", true))
			}
		} else {
			attrs = append(attrs, slog.Int("upstream_status", resp.StatusCode))
		}
	}
	logger.LogAttrs(ctx, slog.LevelWarn, "语音上游请求失败", attrs...)
}
