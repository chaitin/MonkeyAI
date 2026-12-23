package selftest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestNullNetNSFileTypes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "runsc")
	if err := unmountNullNetNS(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := unmountNullNetNS(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "null-netns")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := unmountNullNetNS(root); err != nil {
		t.Fatal("普通占位文件不应执行卸载", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/proc/self/ns/net", path); err != nil {
		t.Fatal(err)
	}
	if err := unmountNullNetNS(root); !errors.Is(err, unix.ELOOP) {
		t.Fatal("不应跟随命名空间链接", err)
	}
	if err := os.Symlink(root, root+"-link"); err != nil {
		t.Fatal(err)
	}
	if err := unmountNullNetNS(root + "-link"); err == nil {
		t.Fatal("不应跟随 runsc 目录链接")
	}
}

func TestNetworkNamespaceType(t *testing.T) {
	for _, name := range []string{"net", "mnt"} {
		f, err := os.Open("/proc/self/ns/" + name)
		if err != nil {
			t.Fatal(err)
		}
		ok, err := isNetworkNamespace(int(f.Fd()))
		f.Close()
		if name == "net" && (!ok || err != nil) {
			t.Fatal("未识别真实网络命名空间", err)
		}
		if name != "net" && (ok || err == nil) {
			t.Fatal("未拒绝其他类型的命名空间")
		}
	}
}

func TestGVisorCleanup(t *testing.T) {
	bin := t.TempDir()
	engine := filepath.Join(bin, "monkeyai-engine")
	if err := os.WriteFile(engine, []byte("probe"), 0755); err != nil {
		t.Fatal(err)
	}
	// 在 delete 阶段留下占位文件或异常链接，验证回收顺序及错误合并。
	const script = `#!/bin/sh
set -eu
if [ "$3" = delete ]; then
  if [ "$CASE" = success ]; then touch "$2/null-netns"; else ln -s /proc/self/ns/net "$2/null-netns"; fi
  exit 0
fi
mkdir "$2"
if [ "$CASE" = failed ]; then exit 12; fi
echo v1
`
	if err := os.WriteFile(filepath.Join(bin, "runsc"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"success", "cleanup", "failed"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CASE", name)
			work := t.TempDir()
			err := testGVisor(t.Context(), Config{Engine: engine, Version: "v1"}, work)
			if name == "success" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(work, "runsc", "null-netns")); err != nil {
					t.Fatal("未执行 delete", err)
				}
				return
			}
			if !errors.Is(err, unix.ELOOP) || !strings.Contains(err.Error(), "null-netns") {
				t.Fatal("应保留清理失败原因", err)
			}
			if name == "failed" && !strings.Contains(err.Error(), "exit status 12") {
				t.Fatal("清理错误掩盖了原始失败", err)
			}
		})
	}
}

func TestNullNetNSMount(t *testing.T) {
	if os.Getenv("MONKEYAI_SELFTEST_MOUNT_TEST") != "1" {
		t.Skip("需要显式启用，并在支持绑定挂载的隔离 Linux 测试机执行")
	}
	root := t.TempDir()
	path := filepath.Join(root, "null-netns")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mount("/proc/self/ns/net", path, "", unix.MS_BIND, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Unmount(path, unix.UMOUNT_NOFOLLOW); err != nil && !errors.Is(err, unix.ENOENT) && !errors.Is(err, unix.EINVAL) {
			t.Error(err)
		}
	})
	if err := os.Remove(path); !errors.Is(err, unix.EBUSY) {
		t.Fatal("未复现删除挂载点失败", err)
	}
	busy, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = unmountNullNetNS(root)
	busy.Close()
	if !errors.Is(err, unix.EBUSY) {
		t.Fatal("不得忽略真实的挂载占用", err)
	}
	if err = unmountNullNetNS(root); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal("卸载后仍无法删除占位文件", err)
	}
}
