package storage

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

func TestCollectOnlyRegisteredVolumes(t *testing.T) {
	m, s := manager(t), spec()
	ctx := t.Context()
	mounts, err := m.Ensure(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	other := spec()
	other.EnvironmentID = "other"
	for i := range other.Volumes {
		other.Volumes[i].ID += "2"
	}
	keep, err := m.Ensure(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(keep[0].Source, "keep")
	if err := os.WriteFile(file, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(keep[0].Source, filepath.Join(mounts[0].Source, "link")); err != nil {
		t.Fatal(err)
	}
	check := func(paths []string) error {
		if len(paths) != 3 || paths[0] != mounts[0].Source {
			t.Fatal(paths)
		}
		return nil
	}
	if _, err := m.Collect(ctx, s, true, check); err == nil {
		t.Fatal("允许回收运行目标")
	}
	s.DesiredState = lifecycle.DesiredDeleted
	if paths, err := m.Collect(ctx, s, false, check); err != nil || len(paths) != 3 || paths[0] != mounts[0].Source {
		t.Fatal(paths, err)
	}
	if _, err := m.Collect(ctx, s, true, func([]string) error { return errors.New("有引用") }); err == nil {
		t.Fatal("忽略引用检查")
	}
	if records, err := m.loadRecords(); err != nil || len(records) != 6 {
		t.Fatal(records, err)
	}
	for _, mount := range mounts {
		if _, err := os.Stat(mount.Source); err != nil {
			t.Fatal(err)
		}
	}
	// 模拟上一次回收只删掉了一个目录。
	if err := os.Remove(mounts[1].Source); err != nil {
		t.Fatal(err)
	}
	if paths, err := m.Collect(ctx, s, true, check); err != nil || len(paths) != 3 {
		t.Fatal(paths, err)
	}
	for _, mount := range mounts {
		if _, err := os.Lstat(mount.Source); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(mount, err)
		}
	}
	if records, err := m.loadRecords(); err != nil || len(records) != 3 || records[other.Volumes[0].ID].Environment != "other" {
		t.Fatal(records, err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "safe" {
		t.Fatal(string(data), err)
	}
	if paths, err := m.Collect(ctx, s, true, check); err != nil || len(paths) != 0 {
		t.Fatal("重复执行不是空操作", paths, err)
	}
}

func TestCollectRefusesUnsafeBindingBeforeAnyRemoval(t *testing.T) {
	for _, mode := range []string{"owner", "purpose", "symlink", "mapping", "quota", "unready"} {
		t.Run(mode, func(t *testing.T) {
			m, s := manager(t), spec()
			mounts, err := m.Ensure(t.Context(), s)
			if err != nil {
				t.Fatal(err)
			}
			records, err := m.loadRecords()
			if err != nil {
				t.Fatal(err)
			}
			id := s.Volumes[2].ID
			r := records[id]
			switch mode {
			case "owner":
				r.Environment = "other"
			case "purpose":
				r.Volume.Purpose = "home"
			case "quota":
				r.Project = 12
			case "unready":
				r.Ready = false
			case "symlink":
				if err := os.Rename(mounts[2].Source, mounts[2].Source+"-old"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(t.TempDir(), mounts[2].Source); err != nil {
					t.Fatal(err)
				}
			}
			records[id] = r
			if mode == "mapping" {
				delete(records, id)
			}
			if err := m.saveRecords(records); err != nil {
				t.Fatal(err)
			}
			s.DesiredState = lifecycle.DesiredDeleted
			if _, err := m.Collect(t.Context(), s, true, func([]string) error { return nil }); err == nil {
				t.Fatal("未拒绝异常绑定")
			}
			if _, err := os.Stat(mounts[0].Source); err != nil {
				t.Fatal("预检前删除了其他卷", err)
			}
		})
	}
}

func TestCollectResumesOnlyMarkedVolumes(t *testing.T) {
	m, s := manager(t), spec()
	ctx := t.Context()
	mounts, err := m.Ensure(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	s.DesiredState = lifecycle.DesiredDeleted
	verify := func(paths []string) error { return nil }
	staged := trash(filepath.Dir(mounts[0].Source), s.EnvironmentID, s.Volumes[0].ID)
	if err := os.Rename(mounts[0].Source, staged); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Collect(ctx, s, true, verify); err == nil {
		t.Fatal("接管了无标记目录")
	}
	if err := os.Rename(staged, mounts[0].Source); err != nil {
		t.Fatal(err)
	}
	paths, err := m.Collect(ctx, s, false, verify)
	if err != nil {
		t.Fatal(err)
	}
	checks := 0
	busy := errors.New("新增了容器引用")
	_, err = m.Collect(ctx, s, true, func(_ []string) error {
		checks++
		unlock, err := control.Lock(filepath.Join(m.root, "volumes.lock"))
		if err != nil {
			return err
		}
		unlock()
		if checks == 2 {
			return busy
		}
		return nil
	})
	if !errors.Is(err, busy) || checks != 2 {
		t.Fatal("未在全局锁外复查引用", err, checks)
	}
	if _, err := os.Stat(staged); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ensure(ctx, s); err == nil {
		t.Fatal("重新接管了回收中的卷")
	}
	if err := os.RemoveAll(trash(filepath.Dir(paths[1]), s.EnvironmentID, s.Volumes[1].ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Collect(ctx, s, true, func(paths []string) error {
		all := ReferencePaths(s, paths)
		if !slices.Contains(all, staged) || !slices.Contains(all, mounts[0].Source) {
			t.Fatal(all)
		}
		return errors.New("仍然被引用")
	}); err == nil {
		t.Fatal("重试绕过检查")
	}
	if _, err := os.Stat(staged); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Collect(ctx, s, true, verify); err != nil {
		t.Fatal(err)
	}
	if records, err := m.loadRecords(); err != nil || len(records) != 0 {
		t.Fatal(records, err)
	}
	if _, err := os.Lstat(staged); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestMountsBlockCollection(t *testing.T) {
	checkMounts := func(raw string, paths []string) error {
		mounts, err := parseMounts(raw)
		if err != nil {
			return err
		}
		return mounts.Check(paths)
	}
	paths := []string{"/data dir/volumes/abc"}
	for _, p := range []string{"/data\\040dir/volumes", "/data\\040dir/volumes/abc", "/data\\040dir/volumes/abc/nested"} {
		if err := checkMounts("1 2 0:1 / "+p+" rw - ext4 dev rw", paths); err == nil {
			t.Fatal(p)
		}
	}
	if err := checkMounts("1 2 0:1 / /data\\040dir/volumes/abcd rw - ext4 dev rw", paths); err != nil {
		t.Fatal(err)
	}
	if err := checkMounts("", paths); err == nil {
		t.Fatal("挂载表为空未拒绝")
	}
}
