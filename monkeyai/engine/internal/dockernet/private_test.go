package dockernet

import (
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestPrivateCIDRRules(t *testing.T) {
	n := Network{ID: strings.Repeat("a", 64), Labels: map[string]string{"io.monkeyai.dns": "10.2.0.53"}}
	n.IPAM.Config = append(n.IPAM.Config, struct{ Subnet, Gateway string }{"172.28.0.0/16", "172.28.0.1"})
	prefix := netip.MustParsePrefix("10.2.98.116/32")
	if err := ValidatePrivateCIDRs([]netip.Prefix{prefix}); err != nil {
		t.Fatal(err)
	}
	defaultRules, privateRules := rules(n, "test", Access{}), rules(n, "test", Access{Private: []netip.Prefix{prefix, netip.MustParsePrefix("10.2.98.0/24")}})
	if strings.Contains(defaultRules, prefix.String()) {
		t.Fatal("默认规则放行了私网地址")
	}
	pos := 0
	for _, want := range []string{"fib daddr type local drop", "ip daddr 10.2.0.53 tcp dport 53 accept", "ip daddr 10.2.98.116/32 ct status dnat drop", "ip daddr 10.2.98.116/32 oifname != \"br-aaaaaaaaaaaa\" tcp dport != 53 accept", "ip daddr { " + denied + " } counter drop"} {
		i := strings.Index(privateRules[pos:], want)
		if i < 0 {
			t.Fatalf("未按预期顺序生成规则：%s", want)
		}
		pos += i + len(want)
	}
	if os.Getenv("MONKEYAI_NFT_CHECK_TEST") == "1" {
		cmd := exec.CommandContext(t.Context(), "nft", "--check", "--file", "-")
		cmd.Stdin = strings.NewReader(privateRules)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("nftables 校验失败：%v: %s", err, out)
		}
	}
}
func TestServerTCPRules(t *testing.T) {
	n := Network{ID: strings.Repeat("a", 64)}
	n.IPAM.Config = append(n.IPAM.Config, struct{ Subnet, Gateway string }{"172.28.0.0/16", "172.28.0.1"})
	a := Access{Server: []netip.AddrPort{netip.MustParseAddrPort("10.20.30.40:8443")}}
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	r := rules(n, "spec", a)
	_, tail, ok := strings.Cut(r, "fib daddr type local drop")
	if !ok || !strings.Contains(tail, `ip daddr 10.20.30.40 ct status dnat drop
ip daddr 10.20.30.40 oifname != "br-aaaaaaaaaaaa" tcp dport 8443 accept
 ip daddr { `+denied) || strings.Count(r, "10.20.30.40") != 2 {
		t.Fatal(r)
	}
	for _, addr := range []string{"127.0.0.1:80", "10.2.3.4:0", "10.2.3.4:53", "169.254.169.254:80", "100.100.100.200:80", "[::1]:8080", "1.1.1.1:443"} {
		a.Server[0] = netip.MustParseAddrPort(addr)
		if a.Validate() == nil {
			t.Fatal(addr)
		}
	}
}
