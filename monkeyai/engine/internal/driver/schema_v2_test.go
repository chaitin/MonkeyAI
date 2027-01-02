package driver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/dockerapi"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/initbin"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/standalone"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/storage"
)

func TestUpdateBeforeFirstContainer(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.NotFoundHandler()}
	go srv.Serve(ln)
	defer srv.Close()
	s := sample()
	s.NetworkPolicy, s.SandboxRoot, s.PersistentContainer = "public-only", true, true
	s.SchemaVersion, s.InitDigest = lifecycle.SchemaV2, strings.Repeat("a", 64)
	s.DesiredState, s.Generation = lifecycle.DesiredStopped, 3
	s.Volumes[1].Purpose = "root_home"
	s.Volumes = append(s.Volumes, lifecycle.Volume{ID: "homes", Purpose: "home_tree"})
	s.Runtime = &lifecycle.Runtime{Server: "https://server.example", ServerID: "server", UserID: "user"}
	s.RuntimePackage = &lifecycle.RuntimePackage{Version: "26.1228.1", Architecture: runtime.GOARCH, RuntimeRevision: strings.Repeat("a", 40), EngineRevision: strings.Repeat("b", 40), Files: map[string]lifecycle.RuntimeFile{"monkeyai-runtime": {SHA256: strings.Repeat("c", 64), Size: 16}}}
	vol, err := storage.New(filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	initial := s
	initial.Generation, initial.DesiredState = 1, lifecycle.DesiredRunning
	mounts, err := vol.Ensure(t.Context(), initial)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	d := (&Driver{client: dockerapi.New(socket), root: filepath.Join(root, "instances"), volumes: vol}).WithRuntimeUpdater(func(context.Context, lifecycle.Spec) error { calls++; return nil })
	defer d.Close()
	if err := os.MkdirAll(d.instanceDir(s), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d.instanceDir(s), "spec.json"), []byte(fingerprint(s)), 0600); err != nil {
		t.Fatal(err)
	}
	store := lifecycle.FileStore{Root: filepath.Join(root, "states")}
	state := lifecycle.State{Spec: s, Phase: lifecycle.PhaseStopped, ProviderRef: s.InstanceID}
	if err := store.Save(s.EnvironmentID, state); err != nil {
		t.Fatal(err)
	}
	if err := d.UpdateRuntime(t.Context(), s); err == nil {
		t.Fatal("接管了丢失的容器")
	}
	state.ProviderRef = ""
	if err := store.Save(s.EnvironmentID, state); err != nil {
		t.Fatal(err)
	}
	if err := d.UpdateRuntime(t.Context(), s); err != nil || calls != 1 {
		t.Fatal("未能修复首次安装失败的受管运行时", calls, err)
	}
	if err := os.Remove(mounts[3].Source); err != nil {
		t.Fatal(err)
	}
	if err := d.UpdateRuntime(t.Context(), s); err == nil || calls != 1 {
		t.Fatal("未拒绝卷缺失的环境")
	}
	registry := filepath.Join(root, "data", "volumes.json")
	raw, err := os.ReadFile(registry)
	if err != nil {
		t.Fatal(err)
	}
	var records map[string]storage.Record
	if err := json.Unmarshal(raw, &records); err != nil {
		t.Fatal(err)
	}
	delete(records, s.Volumes[3].ID)
	raw, _ = json.Marshal(records)
	if err := os.WriteFile(registry, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.RuntimeVersion(t.Context(), s); err == nil {
		t.Fatal("版本查询接受缺卷")
	}
	if _, err := os.Lstat(mounts[3].Source); !os.IsNotExist(err) {
		t.Fatal("版本查询重新创建了缺失的卷")
	}
	if after, err := os.ReadFile(registry); err != nil || string(after) != string(raw) {
		t.Fatal("版本查询重写了卷登记", err)
	}
	if err := d.UpdateRuntime(t.Context(), s); err == nil || calls != 1 {
		t.Fatal("查询后重试绕过了缺卷保护")
	}
}

func TestSchemaV2ManagedEntry(t *testing.T) {
	s := sample()
	s.SchemaVersion = lifecycle.SchemaV2
	s.Runtime = &lifecycle.Runtime{}
	s.PersistentContainer = true
	s.SandboxRoot = true
	var image imageInfo
	image.Config.Cmd = []string{"old"}
	image.Config.Env = []string{"HOME=/home/monkey", "USER=test"}
	b := build(s, image, nil, "/data/inst/resolv.conf")
	if !slices.Equal(b.Entrypoint, []string{initbin.Target}) || len(b.Cmd) != 0 || b.WorkingDir != "/root" || b.User != "0:0" || !slices.Contains(b.Env, "HOME=/root") || slices.Contains(b.Env, "HOME=/home/monkey") {
		t.Fatal(b.Config)
	}
	m := b.HostConfig.Mounts[0]
	if !m.ReadOnly || m.Source != "/data/inst/monkeyai-init" || m.Target != initbin.Target || b.HostConfig.Privileged {
		t.Fatal(m)
	}
	files := standalone.Files{Binary: "/test/runtime"}
	if cmd := runtimeCommand(s, files, true); cmd[0] != initbin.Target || cmd[2] != files.Binary {
		t.Fatal(cmd)
	}
	d := &Driver{}
	if _, err := d.runtimeFiles(t.Context(), s); err == nil {
		t.Fatal("回退到镜像内的运行时")
	}
}

func TestManagedRuntimeColdAndWarmStart(t *testing.T) {
	s := sample()
	s.SchemaVersion = lifecycle.SchemaV2
	var active standalone.Files
	updates := 0
	d := new(Driver).WithRuntimeSource(func(context.Context, lifecycle.Spec) (standalone.Files, error) { return active, nil }).WithRuntimeUpdater(func(_ context.Context, spec lifecycle.Spec) error {
		updates++
		active = standalone.Files{Binary: "/var/lib/monkeyai/_engine/releases/26.1.1/monkeyai-runtime", Version: spec.RuntimePackage.Version}
		return nil
	})
	if err := d.ensureManagedRuntime(t.Context(), s); err == nil || updates != 0 {
		t.Fatal("没有发行资源时不应回退到镜像程序")
	}
	s.RuntimePackage = &lifecycle.RuntimePackage{Version: "26.1.1", Files: map[string]lifecycle.RuntimeFile{"monkeyai-runtime": {}}}
	if err := d.ensureManagedRuntime(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	s.RuntimePackage = nil
	if err := d.ensureManagedRuntime(t.Context(), s); err != nil || updates != 1 {
		t.Fatal("重启重复安装 Runtime", err, updates)
	}
}
