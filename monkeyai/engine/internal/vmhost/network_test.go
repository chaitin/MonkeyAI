package vmhost

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/firecracker"
)

func TestCandidateNetwork(t *testing.T) {
	rate := firecracker.Rate{Bandwidth: firecracker.Bucket{Size: 1 << 20, RefillMS: 100}, Operations: firecracker.Bucket{Size: 100, RefillMS: 100}}
	vm := Config{GuestPool: "172.30.0.0/16", LinkPool: "172.29.0.0/16", DNS: []string{"1.1.1.1"}, NetworkRate: rate}
	for _, host := range []string{"10.20.30.41", "172.29.11.12", "172.30.200.10"} {
		vm.ProxyTCP = []netip.AddrPort{netip.MustParseAddrPort(host + ":3128")}
		raw, err := json.Marshal(vm)
		if err != nil {
			t.Fatal(err)
		}
		cfg := control.Config{DefaultDriver: "firecracker", Firecracker: raw, NetworkConfig: control.NetworkConfig{Proxy: "http://" + host + ":3128", AllowPrivateCIDRs: []netip.Prefix{netip.MustParsePrefix(host + "/32")}}}
		if err := ValidateNetwork(cfg); (err == nil) != (host == "10.20.30.41") {
			t.Fatal(host, err)
		}
	}
}
