package asr

import (
	"context"
	"fmt"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/model"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type bucket struct{ upload, deleted string }

func (s *bucket) Put(_ context.Context, key string, data []byte, kind string) error {
	s.upload = key
	return nil
}
func (s *bucket) Delete(_ context.Context, key string) error { s.deleted = key; return nil }
func (s *bucket) PresignGet(context.Context, string, time.Duration) (string, error) {
	return "https://audio.invalid/sample.wav", nil
}
func TestBatch(t *testing.T) {
	for _, id := range []string{"deepseek-asr", "fun-asr"} {
		t.Run(id, func(t *testing.T) {
			var srv *httptest.Server
			srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/result" && r.Header.Get("Authorization") != "Bearer fixture" {
					t.Error("缺少鉴权")
				}
				switch r.URL.Path {
				case "/deepseek-asr":
					f, _, err := r.FormFile("file")
					if err != nil {
						t.Error(err)
						w.WriteHeader(400)
						return
					}
					defer f.Close()
					data, err := io.ReadAll(f)
					if err != nil || len(data) != 3244 {
						t.Error("上传内容不匹配")
					}
					fmt.Fprint(w, `{"text":"测试","duration_ms":100}`)
				case "/fun-asr":
					if r.Header.Get("X-DashScope-Async") != "enable" {
						t.Error("未开启异步")
					}
					fmt.Fprint(w, `{"output":{"task_id":"test","task_status":"PENDING"}}`)
				case "/api/v1/tasks/test":
					fmt.Fprintf(w, `{"output":{"task_id":"test","task_status":"SUCCEEDED","results":[{"subtask_status":"SUCCEEDED","transcription_url":"https://%s/result"}]}}`, r.Host)
				case "/result":
					if r.Header.Get("Authorization") != "" {
						t.Error("下载不应携带凭据")
					}
					fmt.Fprint(w, `{"transcripts":[{"text":"测试"}],"properties":{"original_duration_in_milliseconds":100}}`)
				default:
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			bucket := &bucket{}
			b := &batch{client: srv.Client(), target: model.ASRTarget{Model: model.Model{ModelID: id, BaseURL: srv.URL + "/" + id, APIKey: "fixture"}}, language: "auto", store: bucket, results: make(chan Result, 1)}
			if err := b.Submit(t.Context(), make([]byte, 3244)); err != nil {
				t.Fatal(err)
			}
			select {
			case r := <-b.Results():
				if r.Err != nil || !r.Done || !r.Final || r.Text != "测试" || r.Duration == nil || *r.Duration != 100 {
					t.Fatal(r)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("识别超时")
			}
			if bucket.upload != bucket.deleted || (id == "fun-asr") != (bucket.upload != "") {
				t.Fatal("对象清理错误")
			}
		})
	}
}
