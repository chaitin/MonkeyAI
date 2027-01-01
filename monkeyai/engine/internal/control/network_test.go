package control

import (
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestRuntimeDirectServer(t *testing.T) {
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	c := Config{Server: "https://control.example", ServerURL: "https://private.example:8443", NetworkConfig: NetworkConfig{Proxy: "http://10.2.98.120:3128", NoProxy: "localhost,.direct.example", ServerTCP: []netip.AddrPort{netip.MustParseAddrPort("10.20.30.40:8443")}}}
	client, err := c.Client(key)
	if err != nil {
		t.Fatal(err)
	}
	for address, direct := range map[string]bool{c.ServerURL: true, "https://service.direct.example": true, "https://10.20.30.41": false, c.Server: false} {
		r, _ := http.NewRequest("GET", address, nil)
		p, err := client.HTTP.Transport.(*http.Transport).Proxy(r)
		if err != nil || (p == nil) != direct {
			t.Fatal(address, p, err)
		}
	}
	if got := c.EffectiveNetwork(); got.NoProxy != "localhost,.direct.example,private.example" || got.bypass("PRIVATE.EXAMPLE").NoProxy != got.NoProxy {
		t.Fatal(got.NoProxy)
	}
	c.DefaultDriver = "firecracker"
	c.ServerTCP = nil
	c.Firecracker = json.RawMessage(`{"exceptions":[{"ip":"10.20.30.40","port":8443}]}`)
	if got := c.EffectiveNetwork(); got.NoProxy != "localhost,.direct.example,private.example" {
		t.Fatal(got.NoProxy)
	}
	c.ServerURL = ""
	if c.EffectiveNetwork().NoProxy != c.NoProxy {
		t.Fatal("恢复默认地址未去除临时直连规则")
	}
	if c.NoProxy != "localhost,.direct.example" {
		t.Fatal("覆盖了用户配置")
	}
}

func TestHostProxyAndDirectExceptions(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.URL.String())
	}))
	defer proxy.Close()
	cfg := Config{Server: "http://control.example", ServerURL: "http://private.example", NetworkConfig: NetworkConfig{Proxy: proxy.URL, NoProxy: "10.2.98.0/24,.direct.example"}}
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	client, err := cfg.Client(key)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.HTTP.Get(client.URL + "/api/host/v1/time")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || string(body) != "http://private.example/api/host/v1/time" || client.Server != cfg.Server {
		t.Fatalf("请求未按预期代理或签名地址被更改: %s, %v", body, err)
	}
	for _, address := range []string{"http://10.2.98.116", "https://service.direct.example", "http://127.0.0.1"} {
		r, _ := http.NewRequest("GET", address, nil)
		if u, err := client.HTTP.Transport.(*http.Transport).Proxy(r); u != nil || err != nil {
			t.Fatalf("未直连 %s: %v, %v", address, u, err)
		}
	}
}

func TestOldVMRouteRetainedAcrossServerChanges(t *testing.T) {
	old := "https://old.example"
	current := "https://new.example"
	c := Config{Server: "https://control.example", ServerURL: current, DefaultDriver: "firecracker", PreviousURLs: []string{old}, Firecracker: json.RawMessage(`{"exceptions":[{"ip":"1.1.1.1","port":443}],"keep":true}`), RuntimeRoutes: []RuntimeRoute{{URL: old, VMExceptions: json.RawMessage(`[{"ip":"10.2.3.4","port":443}]`), Targets: []string{RouteKey("vm", "disk", 2)}}}, NetworkConfig: NetworkConfig{Proxy: "http://proxy.example:8080", NoProxy: "localhost"}}
	active := c.ForRuntime("vm", "disk", 2)
	if active.ServerURL != old || active.EffectiveNetwork().NoProxy != "localhost,old.example" || c.EffectiveNetwork().NoProxy != "localhost" {
		t.Fatal("运行中 VM 未保留本代次的直连地址")
	}
	if next := c.ForRuntime("vm", "disk", 4); next.ServerURL != current || next.EffectiveNetwork().NoProxy != "localhost" {
		t.Fatal("重启后遗留旧规则")
	}
}

func TestRunningRouteExpiresOnRestart(t *testing.T) {
	current := netip.MustParseAddrPort("10.20.30.40:8443")
	old := netip.MustParseAddrPort("10.20.30.41:8080")
	c := Config{Server: "https://control.example", ServerURL: "https://10.20.30.40:8443", NetworkConfig: NetworkConfig{ServerTCP: []netip.AddrPort{current}}, RuntimeRoutes: []RuntimeRoute{{URL: "http://10.20.30.41:8080", TCP: []netip.AddrPort{old}, Targets: []string{RouteKey("env", "instance", 1)}}}}
	for _, tt := range []struct {
		env, instance string
		generation    int64
		want          netip.AddrPort
	}{{"env", "instance", 1, old}, {"env", "other", 1, current}, {"other", "instance", 1, current}, {"env", "instance", 3, current}} {
		got := c.ForRuntime(tt.env, tt.instance, tt.generation)
		if len(got.ServerTCP) != 1 || got.ServerTCP[0] != tt.want || c.ServerTCP[0] != current {
			t.Fatal(tt, got)
		}
	}
}

func TestServerAccessBoundToURL(t *testing.T) {
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	c := Config{Server: "https://control.example", ServerURL: "https://10.20.30.40:8443", NetworkConfig: NetworkConfig{ServerTCP: []netip.AddrPort{netip.MustParseAddrPort("10.20.30.40:8443")}}}
	if _, err := c.Client(key); err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"", "https://10.20.30.40:80", "https://10.20.30.41:8443"} {
		c.ServerURL = addr
		if _, err := c.Client(key); err == nil {
			t.Fatal("接受了不匹配的例外", addr)
		}
	}
}

func TestNetworkConfigRejectsUnsafeSettings(t *testing.T) {
	for _, raw := range []string{
		`{"proxy":"http://user:secret@proxy.example"}`,
		`{"proxy":"socks5://proxy.example"}`,
		`{"proxy":"http://proxy.example:0"}`,
		`{"no_proxy":"10.2.98.116"}`,
		`{"allow_private_cidrs":["0.0.0.0/0"]}`,
		`{"allow_private_cidrs":["169.254.169.254/32"]}`,
		`{"allow_private_cidrs":["10.2.98.116/24"]}`,
	} {
		var c NetworkConfig
		if err := json.Unmarshal([]byte(raw), &c); err == nil && c.Validate() == nil {
			t.Fatalf("接受无效配置：%s", raw)
		}
	}
}
