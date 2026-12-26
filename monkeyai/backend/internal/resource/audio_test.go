package resource

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type audioTransport struct{ calls int }

func (t *audioTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.calls++
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: http.NoBody, Request: r}, nil
}

func TestAudioStore(t *testing.T) {
	s := &S3{bucket: "private", client: s3.New(s3.Options{Region: "us-east-1", Credentials: credentials.NewStaticCredentialsProvider("fixture", "fixture", ""), UsePathStyle: true, BaseEndpoint: aws.String("https://internal.invalid")})}
	tr := &audioTransport{}
	for _, bad := range []string{"", "http://storage.invalid", "https://name@storage.invalid", "https://storage.invalid/?x=1", "https://storage.invalid/bucket"} {
		if _, err := s.AudioStore(bad, tr); err == nil {
			t.Fatal("错误接受了非法的存储地址")
		}
	}
	audio, err := s.AudioStore("https://audio.invalid", tr)
	if err != nil {
		t.Fatal(err)
	}
	key := "asr/sample.wav"
	if err = audio.Put(t.Context(), key, []byte{0, 0}, "audio/wav"); err != nil {
		t.Fatal(err)
	}
	for store, host := range map[*S3]string{s: "internal.invalid", audio: "audio.invalid"} {
		raw, err := store.PresignGet(context.Background(), key, 5*time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host != host || u.Path != "/private/"+key || u.Query().Get("X-Amz-Expires") != "300" || u.Query().Get("X-Amz-Signature") == "" {
			t.Fatal("预签名目标或有效期错误")
		}
	}
	if err = audio.Delete(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	if tr.calls != 2 {
		t.Fatal(tr.calls)
	}
}
