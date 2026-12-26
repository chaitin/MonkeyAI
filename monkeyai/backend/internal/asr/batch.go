package asr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/model"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/netpolicy"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/upstream"
)

type storage interface {
	Put(context.Context, string, []byte, string) error
	PresignGet(context.Context, string, time.Duration) (string, error)
	Delete(context.Context, string) error
}

type AudioJournal interface {
	TrackAudio(context.Context, string, string) error
	ClearAudio(context.Context, string) error
	SaveAudioTask(context.Context, string, string) error
}

type batch struct {
	journal  AudioJournal
	id       string
	client   *http.Client
	target   model.ASRTarget
	language string
	store    storage
	signed   string
	results  chan Result
}

func (b *batch) Audio(context.Context, []byte) error { return ErrInvalid }
func (b *batch) Results() <-chan Result              { return b.results }
func (b *batch) Close()                              {}
func (b *batch) Submit(ctx context.Context, wav []byte) error {
	if len(wav) <= 44 || len(wav) > 3840044 {
		return ErrInvalid
	}
	ctx = netpolicy.WithModelOwner(ctx, "system")
	go func() {
		var r Result
		if b.target.ModelID == "fun-asr" {
			r = b.fun(ctx, wav)
		} else {
			r = b.deepseek(ctx, wav)
		}
		r.Final = true
		r.Index = 1
		r.Done = true
		select {
		case b.results <- r:
		case <-ctx.Done():
		}
	}()
	return nil
}

type StatusError struct {
	Status int
}

func (e *StatusError) Error() string { return e.Unwrap().Error() }

func (e *StatusError) Unwrap() error {
	switch e.Status {
	case 401, 403:
		return ErrAuth
	case 429, 503:
		return ErrBusy
	case 408, 504:
		return context.DeadlineExceeded
	default:
		return ErrInvalid
	}
}

type batchReply struct {
	stage  string
	status int
	body   []byte
}

func (b *batch) invalid(ctx context.Context, reply batchReply, reason string) error {
	attrs := businessAttrs(reply.body, append(secrets(b.target), b.signed)...)
	failureLogger(ctx, b.target, reply.stage).With("upstream_status", reply.status, "error", ErrInvalid).
		LogAttrs(ctx, slog.LevelWarn, reason, attrs...)
	return ErrInvalid
}

func (b *batch) request(ctx context.Context, endpoint, contentType string, body io.Reader, auth bool, dst any) (batchReply, error) {
	method, stage := http.MethodGet, "poll"
	if body != nil {
		method, stage = http.MethodPost, "submit"
	} else if !auth {
		stage = "download"
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		logHTTPFailure(ctx, b.target, stage, method, endpoint, nil, err, b.signed)
		return batchReply{}, ErrInvalid
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+b.target.APIKey)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if contentType == "application/json" {
		req.Header.Set("X-DashScope-Async", "enable")
	}
	resp, err := b.client.Do(req)
	if err != nil {
		logHTTPFailure(ctx, b.target, stage, method, endpoint, nil, err, b.signed)
		if errors.Is(err, context.DeadlineExceeded) {
			return batchReply{}, context.DeadlineExceeded
		}
		return batchReply{}, ErrConnection
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		logHTTPFailure(ctx, b.target, stage, method, endpoint, resp, nil, b.signed)
		return batchReply{}, &StatusError{Status: resp.StatusCode}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err == nil {
		if len(raw) > 4<<20 {
			err = errors.New("语音上游响应超过 4 MiB")
		} else {
			err = json.Unmarshal(raw, dst)
		}
	}
	if err != nil {
		logHTTPFailure(ctx, b.target, stage, method, endpoint, resp, err, b.signed)
		return batchReply{}, ErrInvalid
	}
	return batchReply{stage, resp.StatusCode, raw}, nil
}
func (b *batch) deepseek(ctx context.Context, wav []byte) Result {
	// 分段拼装 multipart，避免再拷贝整段 WAV。
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if _, err := w.CreateFormFile("file", "audio.wav"); err != nil {
		return Result{Err: err}
	}
	head := buf.Len()
	if err := w.Close(); err != nil {
		return Result{Err: err}
	}
	body := io.MultiReader(bytes.NewReader(buf.Bytes()[:head]), bytes.NewReader(wav), bytes.NewReader(buf.Bytes()[head:]))
	var resp struct {
		Text     *string `json:"text"`
		ID       string  `json:"request_id"`
		Duration *int64  `json:"duration_ms"`
	}
	reply, err := b.request(ctx, b.target.BaseURL, w.FormDataContentType(), body, true, &resp)
	if err != nil {
		return Result{Err: err}
	}
	if resp.Text == nil {
		return Result{Err: b.invalid(ctx, reply, "语音上游未返回识别文本")}
	}
	return Result{Text: *resp.Text, TaskID: resp.ID, Duration: resp.Duration}
}

type taskResponse struct {
	Output struct {
		ID      string `json:"task_id"`
		Status  string `json:"task_status"`
		Results []struct {
			Status string `json:"subtask_status"`
			URL    string `json:"transcription_url"`
		} `json:"results"`
	} `json:"output"`
}

func (b *batch) fun(ctx context.Context, wav []byte) Result {
	if b.store == nil {
		return Result{Err: ErrInvalid}
	}
	if b.id == "" {
		b.id = resource.ID()
	}
	if b.journal != nil {
		if err := b.journal.TrackAudio(ctx, b.id, b.target.ProxyID); err != nil {
			return Result{Err: err}
		}
	}
	key := "asr/" + b.id + ".wav"
	defer func() {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := b.store.Delete(c, key); err != nil {
			logger := failureLogger(c, b.target, "delete").With(slog.GroupAttrs("", upstream.TransportAttrs(err, secrets(b.target)...)...))
			if b.journal == nil {
				logger.ErrorContext(c, "语音测试样本删除失败，请检查私有桶生命周期", "probe_id", b.id)
			} else {
				logger.ErrorContext(c, "语音对象删除失败，等待后台重试", "transaction_id", b.id)
			}
		} else if b.journal != nil {
			if err := b.journal.ClearAudio(c, b.id); err != nil {
				slog.With("error", err, "transaction_id", b.id).WarnContext(c, "更新语音对象清理状态失败")
			}
		}
	}()
	if err := b.store.Put(ctx, key, wav, "audio/wav"); err != nil {
		logTransport(ctx, b.target, "upload", err)
		return Result{Err: ErrConnection}
	}
	signed, err := b.store.PresignGet(ctx, key, 5*time.Minute)
	if err != nil {
		logTransport(ctx, b.target, "presign", err)
		return Result{Err: ErrConnection}
	}
	b.signed = signed
	params := map[string]any{"channel_id": []int{0}, "diarization_enabled": false}
	if b.language != "auto" {
		params["language_hints"] = []string{strings.Split(b.language, "-")[0]}
	}
	request, err := json.Marshal(map[string]any{"model": "fun-asr", "input": map[string]any{"file_urls": []string{signed}}, "parameters": params})
	if err != nil {
		return Result{Err: err}
	}
	var task taskResponse
	reply, err := b.request(ctx, b.target.BaseURL, "application/json", bytes.NewReader(request), true, &task)
	if err != nil {
		return Result{Err: err}
	}
	id := task.Output.ID
	if id == "" || strings.ContainsAny(id, "/?.#") {
		return Result{Err: b.invalid(ctx, reply, "百炼未返回有效的语音任务 ID")}
	}
	if b.journal != nil {
		c, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		err = b.journal.SaveAudioTask(c, b.id, id)
		stop()
		if err != nil {
			return Result{Err: err}
		}
	}
	root, err := url.Parse(b.target.BaseURL)
	if err != nil {
		return Result{Err: ErrInvalid}
	}
	poll := root
	poll.Path = "/api/v1/tasks/" + id
	poll.RawPath = ""
	delay := 500 * time.Millisecond
	for task.Output.Status == "PENDING" || task.Output.Status == "RUNNING" {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				logTransport(ctx, b.target, "poll", ctx.Err())
			}
			return Result{Err: ctx.Err(), TaskID: id}
		case <-time.After(delay):
		}
		delay = min(2*time.Second, delay*2)
		task = taskResponse{}
		if reply, err = b.request(ctx, poll.String(), "", nil, true, &task); err != nil {
			return Result{Err: err, TaskID: id}
		}
		if task.Output.ID != "" && task.Output.ID != id {
			return Result{Err: b.invalid(ctx, reply, "百炼返回的语音任务 ID 不匹配"), TaskID: id}
		}
	}
	if task.Output.Status != "SUCCEEDED" || len(task.Output.Results) != 1 || task.Output.Results[0].Status != "SUCCEEDED" {
		return Result{Err: b.invalid(ctx, reply, "百炼语音任务未成功"), TaskID: id}
	}
	u, err := url.Parse(task.Output.Results[0].URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return Result{Err: b.invalid(ctx, reply, "百炼返回的语音结果地址无效"), TaskID: id}
	}
	var out struct {
		Transcripts []struct {
			Text *string `json:"text"`
		} `json:"transcripts"`
		Metadata struct {
			Duration *int64 `json:"original_duration_in_milliseconds"`
		} `json:"properties"`
	}
	if reply, err = b.request(ctx, u.String(), "", nil, false, &out); err != nil {
		return Result{Err: err, TaskID: id}
	}
	if len(out.Transcripts) != 1 || out.Transcripts[0].Text == nil {
		return Result{Err: b.invalid(ctx, reply, "百炼语音结果缺少识别文本"), TaskID: id}
	}
	return Result{TaskID: id, Text: *out.Transcripts[0].Text, Duration: out.Metadata.Duration}
}
