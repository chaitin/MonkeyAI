package videogen

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/netpolicy"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/proxy"
)

type videoProxy struct {
	address string
	policy  netpolicy.Transport
}

// 本地地址校验先于代理连接；使用代理 DNS 时，最终地址由出口校验。
func (p videoProxy) RoundTrip(req *http.Request) (*http.Response, error) {
	transport, err := proxy.TransportFor(p.address)
	if err != nil {
		return nil, err
	}
	defer transport.CloseIdleConnections()
	p.policy.Base = transport
	return p.policy.RoundTrip(req)
}

func (s *Service) modelClient(address string) *http.Client {
	return s.clientFor(address, netpolicy.Transport{Check: s.network.CheckModel})
}

func (s *Service) outputClient(target proxy.Target, output string, proxyDNS bool) *http.Client {
	if sameHTTPSOrigin(target.BaseURL, output) {
		return s.modelClient(target.ProxyURL)
	}
	return s.clientFor(target.ProxyURL, netpolicy.Transport{ProxyDNS: proxyDNS, Check: s.checkOutputIPs})
}

func sameHTTPSOrigin(base, output string) bool {
	a, err := url.Parse(base)
	if err != nil || a.Scheme != "https" || a.Hostname() == "" {
		return false
	}
	b, err := url.Parse(output)
	if err != nil || b.Scheme != a.Scheme || b.Hostname() != a.Hostname() || b.User != nil {
		return false
	}
	port := func(u *url.URL) string {
		if u.Port() == "" {
			return "443"
		}
		return u.Port()
	}
	return port(a) == port(b)
}

func (s *Service) checkOutputIPs(ctx context.Context, ips []netip.Addr) error {
	if err := s.network.CheckModel(ctx, ips); err != nil {
		return err
	}
	for _, ip := range ips {
		if !externalIP(ip) {
			return errAddressBlocked
		}
	}
	return nil
}

func (s *Service) clientFor(address string, policy netpolicy.Transport) *http.Client {
	if s.client != nil {
		return s.client
	}
	var transport http.RoundTripper
	if address == "" {
		policy.Base = proxy.DirectTransport()
		transport = policy
	} else {
		transport = videoProxy{address: address, policy: policy}
	}
	return &http.Client{Transport: transport, Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}
