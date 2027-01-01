package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

func spec() lifecycle.Spec {
	digest := "sha256:" + strings.Repeat("b", 64)
	return lifecycle.Spec{EnvironmentID: "env", InstanceID: "one", Generation: 1, DesiredState: lifecycle.DesiredRunning, Driver: "gvisor", Image: "example.com/image@" + digest, ImageDigest: digest, NetworkPolicy: "isolated", Resource: lifecycle.Resource{CPUMillis: 1000, MemoryBytes: 1 << 30, HostTasks: 512, TemporaryBytes: 64 << 20}, Volumes: []lifecycle.Volume{{ID: "project", Purpose: "workspace", Bytes: 1 << 30, Inodes: 10000}, {ID: "home", Purpose: "home", Bytes: 1 << 30, Inodes: 10000}, {ID: "runtime", Purpose: "runtime", Bytes: 1 << 30, Inodes: 10000}}}
}
func manager(t *testing.T) *Manager {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(filepath.Join(root, "storage"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func TestRebuildRetainsFilesAndDirectories(t *testing.T) {
	m := manager(t)
	s := spec()
	mounts, err := m.Ensure(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(mounts[0].Source, "user-file")
	if err := os.WriteFile(f, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	s.InstanceID = "two"
	s.Generation = 3
	next, err := m.Ensure(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if next[0] != mounts[0] {
		t.Fatal("重建改变卷映射")
	}
	if raw, err := os.ReadFile(f); err != nil || string(raw) != "preserve" {
		t.Fatal("重建破坏用户文件")
	}
	s.EnvironmentID = "another"
	if _, err := m.Ensure(t.Context(), s); err == nil {
		t.Fatal("允许跨环境复用卷")
	}
}
func TestOrdinaryDirectoriesIgnoreLegacyLimits(t *testing.T) {
	m := manager(t)
	s := spec()
	for i := range s.Volumes {
		s.Volumes[i].Bytes = 0
		s.Volumes[i].Inodes = 0
	}
	mounts, err := m.Ensure(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	for _, mount := range mounts {
		if err := os.WriteFile(filepath.Join(mount.Source, "file"), []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// 旧协议可能继续携带容量，目录管理不据此设置或调整配额。
	s = spec()
	if _, err := m.Ensure(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(m.root, "volumes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var records map[string]Record
	if err := json.Unmarshal(raw, &records); err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		if r.Project != 0 || !r.Ready {
			t.Fatal("目录状态异常")
		}
	}
	r := records["project"]
	r.Project = 10000
	records["project"] = r
	raw, _ = json.Marshal(records)
	if err := os.WriteFile(filepath.Join(m.root, "volumes.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ensure(t.Context(), s); err == nil {
		t.Fatal("不能静默接管带旧配额的卷")
	}
	if data, err := os.ReadFile(filepath.Join(mounts[0].Source, "file")); err != nil || string(data) != "keep" {
		t.Fatal("破坏已有数据")
	}
}
func TestMissingMappingAndSymlinkFailClosed(t *testing.T) {
	m := manager(t)
	s := spec()
	mounts, err := m.Ensure(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(mounts[0].Source); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), mounts[0].Source); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ensure(t.Context(), s); err == nil {
		t.Fatal("接受符号链接卷")
	}
	os.Remove(filepath.Join(m.root, "volumes.json"))
	if _, err := m.Ensure(t.Context(), s); err == nil {
		t.Fatal("映射丢失后重新分配项目 ID")
	}
}

func TestFirstAllocationAfterStop(t *testing.T) {
	m, s := manager(t), spec()
	s.Generation = 3
	mounts, err := m.Ensure(t.Context(), s)
	if err != nil || len(mounts) != len(s.Volumes) {
		t.Fatal("首次分配不应依赖代次", mounts, err)
	}
	if err := os.Remove(mounts[1].Source); err != nil {
		t.Fatal(err)
	}
	records, err := m.loadRecords()
	if err != nil {
		t.Fatal(err)
	}
	delete(records, s.Volumes[1].ID)
	if err := m.saveRecords(records); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ensure(t.Context(), s); err == nil {
		t.Fatal("不能重新分配丢失的已有卷")
	}
	if _, err := os.Lstat(mounts[1].Source); !os.IsNotExist(err) {
		t.Fatal("重新创建了缺失卷", err)
	}
}

func TestInterruptedDirectoryCreationResumes(t *testing.T) {
	m := manager(t)
	s := spec()
	if err := PrivateDir(m.root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.root, "volumes"), []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ensure(t.Context(), s); err == nil {
		t.Fatal("目录创建失败仍成功")
	}
	if err := os.Remove(filepath.Join(m.root, "volumes")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ensure(t.Context(), s); err != nil {
		t.Fatal(err)
	}
}

func TestRootVolumesCannotChangeIdentity(t *testing.T) {
	m, s := manager(t), spec()
	s.SandboxRoot, s.PersistentContainer = true, true
	mounts, err := m.Ensure(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mounts {
		if m.Target == "/var/lib/monkeyai" {
			for _, name := range []string{"state", "state.maintenance.lock"} {
				if _, err := os.Stat(filepath.Join(m.Source, name)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	s.SandboxRoot = false
	if _, err = m.Ensure(t.Context(), s); err == nil {
		t.Fatal("以旧身份接管了 root 卷")
	}
}

func TestUnregisteredDirectoryIsNotAdopted(t *testing.T) {
	m := manager(t)
	s := spec()
	dir := filepath.Join(m.root, "volumes", Key(s.Volumes[0].ID))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "user-data")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.root, "volumes.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ensure(t.Context(), s); err == nil {
		t.Fatal("接管了没有绑定的非空目录")
	}
	if records, err := m.loadRecords(); err != nil || len(records) != 0 {
		t.Fatal("未登记目录不应被加入卷登记表", err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Fatal("改变了原始数据")
	}
}
func TestLegacyUpdateOnlyPreparesRuntime(t *testing.T) {
	m, s := manager(t), spec()
	s.PersistentContainer = true
	s.NetworkPolicy = "public-only"
	s.Runtime = &lifecycle.Runtime{Server: "https://example.org", ServerID: "server", UserID: "user"}
	mounts, err := m.Ensure(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mounts[1].Source, 0750); err != nil {
		t.Fatal(err)
	}
	s.Generation++
	s.DesiredState = lifecycle.DesiredStopped
	s.RuntimePackage = &lifecycle.RuntimePackage{Version: "26.1228.1", Architecture: "amd64", RuntimeRevision: strings.Repeat("a", 40), EngineRevision: strings.Repeat("b", 40), Files: map[string]lifecycle.RuntimeFile{"monkeyai-runtime": {SHA256: strings.Repeat("c", 64), Size: 16}}}
	updated, err := m.PrepareUpdate(t.Context(), s)
	if err != nil || len(updated) != len(mounts) || updated[2] != mounts[2] {
		t.Fatal(updated, err)
	}
	if st, err := os.Stat(mounts[1].Source); err != nil || st.Mode().Perm() != 0750 {
		t.Fatal("首次独立升级修改了旧用户卷权限", err)
	}
	if err := os.Remove(filepath.Join(mounts[2].Source, "state.maintenance.lock")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PrepareUpdate(t.Context(), s); err == nil {
		t.Fatal("升级重建了已丢失的维护锁")
	}
}

func TestSchemaV2Volumes(t *testing.T) {
	s := spec()
	s.SchemaVersion, s.InitDigest = lifecycle.SchemaV2, strings.Repeat("a", 64)
	s.NetworkPolicy, s.PersistentContainer, s.SandboxRoot = "public-only", true, true
	s.Runtime = &lifecycle.Runtime{Server: "https://example.org", ServerID: "server", UserID: "user"}
	if s.Validate() == nil {
		t.Fatal("新版容器接受了旧三卷")
	}
	s.Volumes[1].Purpose = "root_home"
	s.Volumes = append(s.Volumes, lifecycle.Volume{ID: "tree", Purpose: "home_tree"})
	m := manager(t)
	mounts, err := m.Ensure(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	for i, target := range []string{"/workspace", "/root", "/var/lib/monkeyai", "/home"} {
		if mounts[i].Target != target {
			t.Fatal(mounts)
		}
	}
	for i, mode := range map[int]os.FileMode{1: 0700, 3: 0755} {
		st, err := os.Stat(mounts[i].Source)
		if err != nil || st.Mode().Perm() != mode {
			t.Fatalf("卷权限错误 %v %v", st, err)
		}
	}
	alice := filepath.Join(mounts[3].Source, "alice")
	if err := os.Mkdir(alice, 0700); err != nil {
		t.Fatal(err)
	}
	s.Generation++
	if _, err := m.Ensure(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(alice); err != nil || st.Mode().Perm() != 0700 {
		t.Fatal("用户目录被重置")
	}
	s.Volumes[3].Purpose = "home"
	if s.Validate() == nil {
		t.Fatal("新版容器接受了旧 home")
	}
	s.Volumes[3].Purpose = "home_tree"
	s.DesiredState = lifecycle.DesiredDeleted
	check := func(paths []string) error {
		if len(paths) != 4 || paths[3] != mounts[3].Source {
			t.Fatal("回收范围未覆盖完整的四卷", paths)
		}
		return nil
	}
	if _, err := m.Collect(t.Context(), s, false, check); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(alice); err != nil {
		t.Fatal("预览回收时改变了用户目录", err)
	}
	if paths, err := m.Collect(t.Context(), s, true, check); err != nil || len(paths) != 4 {
		t.Fatal(paths, err)
	}
	for _, mount := range mounts {
		if _, err := os.Lstat(mount.Source); !os.IsNotExist(err) {
			t.Fatal("回收后持久卷目录仍存在", mount, err)
		}
	}
}
