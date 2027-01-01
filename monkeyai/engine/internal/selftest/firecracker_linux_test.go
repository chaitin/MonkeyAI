package selftest

import (
	"os"
	"runtime"
	"testing"
)

func TestFirecrackerBoot(t *testing.T) {
	bundle := os.Getenv("MONKEYAI_REAL_FIRECRACKER_BUNDLE")
	if bundle == "" {
		t.Skip("需要 Linux KVM 和已校验的 Firecracker 组件目录")
	}
	report, err := Inspect(t.Context(), Config{
		Driver: "firecracker", Architecture: runtime.GOARCH, Bundle: bundle, DataDir: t.TempDir(),
	})
	if err != nil || !report.Ready || report.Workload {
		t.Fatalf("最小虚拟机启动、vsock 握手或清理失败：%+v, %v", report, err)
	}
}
