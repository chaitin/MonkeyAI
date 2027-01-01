package control

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/dockernet"
	"golang.org/x/net/http/httpproxy"
)

type RuntimeRoute struct {
	VMExceptions json.RawMessage  `json:"vm_exceptions,omitempty"`
	URL          string           `json:"url"`
	TCP          []netip.AddrPort `json:"tcp,omitempty"`
	Targets      []string         `json:"targets"`
}

func RouteKey(env, instance string, generation int64) string {
	return Digest([]byte(env + "\n" + instance + "\n" + strconv.FormatInt(generation, 10)))
}

// 旧入口只绑定切换当时的运行代次。停启后代次改变，旧放行规则随之失效。
func (c Config) ForRuntime(env, instance string, generation int64) Config {
	if len(c.RuntimeRoutes) == 0 {
		return c
	}
	key := RouteKey(env, instance, generation)
	for _, route := range c.RuntimeRoutes {
		if !slices.Contains(route.Targets, key) {
			continue
		}
		current := c.ServerURL
		if current == "" {
			current = c.Server
		}
		previous := route.URL
		if previous == "" {
			previous = c.Server
		}
		c.PreviousURLs = slices.DeleteFunc(slices.Clone(c.PreviousURLs), func(address string) bool { return address == previous })
		if current != previous && !slices.Contains(c.PreviousURLs, current) {
			c.PreviousURLs = append(c.PreviousURLs, current)
		}
		c.ServerURL, c.ServerTCP = route.URL, route.TCP
		if c.DefaultDriver == "firecracker" && len(route.VMExceptions) > 0 {
			var vm map[string]json.RawMessage
			if json.Unmarshal(c.Firecracker, &vm) == nil && vm != nil {
				vm["exceptions"] = route.VMExceptions
				c.Firecracker, _ = json.Marshal(vm)
			}
		}
		break
	}
	return c
}

type NetworkConfig struct {
	ServerTCP         []netip.AddrPort `json:"server_tcp,omitempty"`
	AllowPrivateCIDRs []netip.Prefix   `json:"allow_private_cidrs,omitempty"`
	Proxy             string           `json:"proxy,omitempty"`
	NoProxy           string           `json:"no_proxy,omitempty"`
}

func (c NetworkConfig) Validate() error {
	if err := (dockernet.Access{Server: c.ServerTCP, Private: c.AllowPrivateCIDRs}).Validate(); err != nil {
		return err
	}
	return c.validateProxy(4096)
}

// guest 收到的是已合并的直连列表，额外允许一个域名及逗号。
func (c NetworkConfig) ValidateGuestProxy() error {
	if len(c.Proxy) > 2048 {
		return errors.New("虚拟机代理地址过长")
	}
	return c.validateProxy(4096 + 256)
}

func (c NetworkConfig) validateProxy(limit int) error {
	if strings.ContainsAny(c.NoProxy, "\x00\r\n") || len(c.NoProxy) > limit || c.Proxy == "" && c.NoProxy != "" {
		return errors.New("no_proxy 无效或未配置 proxy")
	}
	if c.Proxy == "" {
		return nil
	}
	u, err := url.Parse(c.Proxy)
	if err == nil {
		port, e := strconv.ParseUint(u.Port(), 10, 16)
		if (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && (u.Path == "" || u.Path == "/") && !u.ForceQuery && u.RawQuery == "" && u.Fragment == "" && !strings.ContainsAny(c.Proxy, "#\r\n\x00") && (u.Port() == "" || e == nil && port != 0) {
			return nil
		}
	}
	return errors.New("proxy 必须为无凭据的 HTTP 或 HTTPS 代理地址")
}

func (c Config) ValidateRuntimeRoute() error {
	if c.ServerURL != "" {
		if err := ValidateServer(c.ServerURL); err != nil {
			return err
		}
	}
	if len(c.PreviousURLs) > 32 {
		return errors.New("历史访问地址过多")
	}
	for _, address := range c.PreviousURLs {
		if err := ValidateServer(address); err != nil {
			return err
		}
	}
	if len(c.ServerTCP) == 0 {
		return nil
	}
	if c.ServerURL == "" || c.DefaultDriver == "firecracker" {
		return errors.New("容器中心服务例外未绑定访问地址")
	}
	u, err := url.Parse(c.ServerURL)
	if err != nil {
		return err
	}
	port := u.Port()
	if port == "" {
		port = "443"
		if u.Scheme == "http" {
			port = "80"
		}
	}
	addr, parseErr := netip.ParseAddr(u.Hostname())
	for _, endpoint := range c.ServerTCP {
		if strconv.Itoa(int(endpoint.Port())) != port || parseErr == nil && addr.Unmap() != endpoint.Addr() {
			return errors.New("容器中心服务例外与访问地址不一致")
		}
	}
	return nil
}

func (c NetworkConfig) bypass(host string) NetworkConfig {
	if c.Proxy == "" || host == "" || strings.ContainsAny(host, ",* \t\r\n") {
		return c
	}
	for _, entry := range strings.Split(c.NoProxy, ",") {
		if strings.EqualFold(strings.TrimSpace(entry), host) || strings.TrimSpace(entry) == "*" {
			return c
		}
	}
	if c.NoProxy != "" {
		c.NoProxy += ","
	}
	c.NoProxy += host
	return c
}

// 使用安装时固定的地址判定内网域名，不在每次巡检时重新解析 DNS。
func (c Config) directServer() string {
	if c.ServerURL == "" {
		return ""
	}
	u, err := url.Parse(c.ServerURL)
	if err != nil {
		return ""
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		if ip.Is4() && ip.IsPrivate() {
			return u.Hostname()
		}
		return ""
	}
	if len(c.ServerTCP) > 0 {
		return u.Hostname()
	}
	if c.DefaultDriver == "firecracker" {
		var vm struct {
			Exceptions []struct {
				IP netip.Addr `json:"ip"`
			} `json:"exceptions"`
		}
		if json.Unmarshal(c.Firecracker, &vm) == nil {
			for _, ex := range vm.Exceptions {
				if ex.IP.Is4() && ex.IP.IsPrivate() {
					return u.Hostname()
				}
			}
		}
	}
	return ""
}

func (c Config) EffectiveNetwork() NetworkConfig { return c.NetworkConfig.bypass(c.directServer()) }

func (c NetworkConfig) proxyFunc() func(*http.Request) (*url.URL, error) {
	p := (&httpproxy.Config{HTTPProxy: c.Proxy, HTTPSProxy: c.Proxy, NoProxy: c.NoProxy}).ProxyFunc()
	return func(r *http.Request) (*url.URL, error) { return p(r.URL) }
}

func (c NetworkConfig) ProxyEnv() []string {
	if c.Proxy == "" {
		return nil
	}
	return []string{"HTTP_PROXY=" + c.Proxy, "http_proxy=" + c.Proxy, "HTTPS_PROXY=" + c.Proxy, "https_proxy=" + c.Proxy, "NO_PROXY=" + c.NoProxy, "no_proxy=" + c.NoProxy}
}
