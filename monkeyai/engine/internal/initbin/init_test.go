package initbin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRetainBeforeFirstCreate(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old, prev := payload, Digest
	defer func() { payload, Digest = old, prev }()
	payload = []byte("first release")
	Digest = digest(payload)
	pinned := Digest
	if err := Retain(root, os.WriteFile); err != nil {
		t.Fatal(err)
	}
	payload = []byte("next release")
	Digest = digest(payload)
	if err := Retain(root, os.WriteFile); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "instance")
	if err := Install(root, path, pinned, os.WriteFile); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "first release" {
		t.Fatal("新程序替换了固定摘要", err)
	}
	cache := filepath.Join(root, "init-cache", pinned)
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	if err := Install(root, path, pinned, os.WriteFile); err != nil {
		t.Fatal("已创建的实例不应依赖缓存", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{pinned, "../instance"} {
		if err := Install(root, path, target, os.WriteFile); err == nil {
			t.Fatal("放行了未知摘要", target)
		}
	}
	if err := os.WriteFile(cache, []byte("corrupt"), 0555); err != nil {
		t.Fatal(err)
	}
	if err := Install(root, path, pinned, os.WriteFile); err == nil {
		t.Fatal("接受已损坏的旧程序")
	}
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "init-cache", Digest), cache); err != nil {
		t.Fatal(err)
	}
	if err := Install(root, path, pinned, os.WriteFile); err == nil {
		t.Fatal("接受缓存链接")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("校验失败后仍写入实例文件")
	}
}

func TestPinnedInit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "init")
	data := []byte("previous release")
	want := digest(data)
	if err := os.WriteFile(file, data, 0555); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(file, want, nil); err != nil {
		t.Fatal("既有实例不能复用固定入口", err)
	}
	if err := Ensure(file, digest([]byte("another release")), nil); err == nil {
		t.Fatal("忽略摘要变化")
	}
	if err := os.Chmod(file, 0755); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(file, want, nil); err == nil {
		t.Fatal("接受可写入口")
	}
}
