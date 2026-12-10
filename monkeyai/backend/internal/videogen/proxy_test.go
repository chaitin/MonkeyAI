package videogen

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVideoProxySendsHostname(t *testing.T) {
	var received string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.URL.Host
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client := (&Service{client: providerClient()}).clientFor(server.URL)
	response, err := client.Get("http://video.invalid/v1/tasks/1")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if received != "video.invalid" {
		t.Fatalf("代理应收到原始域名: %q", received)
	}
	if _, err := client.Get("http://127.0.0.1/v1/tasks/1"); !errors.Is(err, errAddressBlocked) {
		t.Fatalf("内网 IP 应被拦截: %v", err)
	}
}

func TestDownloadClientKeepsProxyModeScoped(t *testing.T) {
	s := &Service{client: providerClient()}
	client := s.clientFor("http://proxy.invalid:10080")
	if got := downloadClient(client).Transport.(videoProxy).proxyDNSName; got != "vidgen.x.ai" {
		t.Fatalf("成品下载未启用供应商域名代理：%q", got)
	}
	if client.Transport.(videoProxy).proxyDNSName != "" {
		t.Fatal("下载不得修改提交或轮询客户端")
	}
	if direct := downloadClient(s.clientFor("")); direct.Transport != s.client.Transport {
		t.Fatal("下载不得改变直连路径")
	}
}
