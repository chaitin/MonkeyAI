package videogen

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/netpolicy"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/proxy"
)

func TestMiniMaxPrivateUpstream(t *testing.T) {
	t.Setenv("MONKEYAI_MCP_ALLOWED_CIDRS", "10.0.0.0/8")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.Method + " " + r.URL.Path {
		case "POST /v2/video_generation":
			_, _ = io.WriteString(w, `{"task_id":"job"}`)
		case "GET /v2/query/video_generation/job":
			_, _ = io.WriteString(w, `{"task":{"status":"running"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var blocked []netip.Prefix
	s := (&Service{}).WithNetworkSettings(func(context.Context) ([]netip.Prefix, error) { return blocked, nil })
	client := s.modelClient("")
	target := proxy.Target{BaseURL: server.URL, UpstreamModel: "MiniMax-H3"}
	input := GenerateInput{Params: map[string]json.RawMessage{"duration_seconds": []byte("6"), "aspect_ratio": []byte(`"16:9"`)}}
	id, err := submitProvider(t.Context(), client, target, input)
	if err != nil || id != "job" {
		t.Fatalf("提交失败: %q, %v", id, err)
	}
	if result, err := queryProvider(t.Context(), client, target, id); err != nil || result.Status != "running" {
		t.Fatalf("轮询失败: %+v, %v", result, err)
	}
	blocked = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	if _, err := submitProvider(t.Context(), client, target, input); !errors.Is(err, netpolicy.ErrDenied) {
		t.Fatalf("提交应被拒绝: %v", err)
	}
	if _, err := queryProvider(t.Context(), client, target, id); !errors.Is(err, netpolicy.ErrDenied) || calls.Load() != 2 {
		t.Fatalf("黑名单请求不应到达上游: %v, 次数 %d", err, calls.Load())
	}
}

func TestVideoProxyChecksDestination(t *testing.T) {
	var received string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.URL.Host
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	var blocked []netip.Prefix
	s := (&Service{}).WithNetworkSettings(func(context.Context) ([]netip.Prefix, error) { return blocked, nil })
	client := s.modelClient(server.URL)
	const upstream = "http://192.168.1.10:8080/v2/query/video_generation/1"
	response, err := client.Get(upstream)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if received != "192.168.1.10:8080" {
		t.Fatalf("代理应收到已校验地址: %q", received)
	}
	blocked = []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	received = ""
	if _, err := client.Get(upstream); !errors.Is(err, netpolicy.ErrDenied) || received != "" {
		t.Fatalf("黑名单请求不应到达代理: %v, %q", err, received)
	}
}

func TestDownloadClientKeepsProxyModeScoped(t *testing.T) {
	s := &Service{}
	target := proxy.Target{BaseURL: "https://model.example", ProxyURL: "http://proxy.invalid:10080"}
	for _, restricted := range []bool{false, true} {
		client := s.outputClient(target, "https://cdn.example/output.mp4", restricted)
		if downloadClient(client).Transport.(videoProxy).policy.ProxyDNS != restricted {
			t.Fatalf("下载未遵守出口设置：%t", restricted)
		}
	}
	ip := []netip.Addr{netip.MustParseAddr("192.168.1.10")}
	for _, output := range []string{"https://model.example:443/output.mp4", "https://model.example:444/output.mp4", "https://other.example/output.mp4"} {
		policy := s.outputClient(target, output, true).Transport.(videoProxy).policy
		err := policy.Check(t.Context(), ip)
		if output == "https://model.example:443/output.mp4" {
			if err != nil || policy.ProxyDNS {
				t.Fatalf("同源视频应连接已校验地址: %v", err)
			}
		} else if !errors.Is(err, errAddressBlocked) {
			t.Fatalf("跨源视频不得访问私网: %v", err)
		}
	}
}
