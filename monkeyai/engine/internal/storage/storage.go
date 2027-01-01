package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

type Mount struct{ Source, Target string }
type Record struct {
	SchemaVersion  lifecycle.SchemaVersion `json:"schema_version,omitempty"`
	SandboxRoot    bool                    `json:"sandbox_root,omitempty"`
	ManagedRuntime bool                    `json:"managed_runtime,omitempty"`
	Environment    string                  `json:"environment"`
	Volume         lifecycle.Volume        `json:"volume"`
	Project        uint32                  `json:"project,omitempty"`
	Ready          bool                    `json:"ready"`
	Collecting     bool                    `json:"collecting,omitempty"`
}

type Manager struct{ root string }

func Key(id string) string { sum := sha256.Sum256([]byte(id)); return hex.EncodeToString(sum[:]) }
func New(root string) (*Manager, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || root == "/" {
		return nil, errors.New("存储根目录无效")
	}
	return &Manager{root: root}, nil
}
func PrivateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	return checkPrivateDir(path)
}

func checkPrivateDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return errors.New("管理目录不能包含符号链接")
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("管理目录必须为 0700")
	}
	return nil
}

// Existing 只核对已登记卷。停启、巡检和升级都不能补登记或创建目录。
func (m *Manager) Existing(s lifecycle.Spec) ([]Mount, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	index, err := m.VolumeIndex()
	if err != nil {
		return nil, err
	}
	return index.mounts(s)
}

func (index *VolumeIndex) mounts(s lifecycle.Spec) ([]Mount, error) {
	if _, err := os.Lstat(collectionMarker(filepath.Dir(index.root), s.EnvironmentID)); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("持久卷正在回收或无法核实回收标记")
	}
	// 回收预览可容忍目录已删除，实例挂载则必须逐一存在。
	s.DesiredState = lifecycle.DesiredStopped
	paths, err := index.Paths(s)
	if err != nil {
		return nil, err
	}
	if len(paths) != len(s.Volumes) {
		return nil, errors.New("持久卷登记不完整")
	}
	mounts := make([]Mount, len(paths))
	for i, v := range s.Volumes {
		r := index.records[v.ID]
		if r.Collecting {
			return nil, errors.New("持久卷正在回收，拒绝复用")
		}
		if s.SchemaVersion == lifecycle.SchemaV2 && v.Purpose == "runtime" && !r.ManagedRuntime {
			return nil, errors.New("新版 runtime 卷未标记为受管目录")
		}
		if r.ManagedRuntime {
			state, err := os.Lstat(filepath.Join(paths[i], "state"))
			if err != nil || !state.IsDir() {
				return nil, errors.New("runtime 状态目录缺失或类型异常")
			}
			lock, err := os.Lstat(filepath.Join(paths[i], "state.maintenance.lock"))
			if err != nil || !lock.Mode().IsRegular() || lock.Size() != 0 {
				return nil, errors.New("runtime 维护锁缺失或类型异常")
			}
		}
		mounts[i] = Mount{paths[i], v.Target()}
	}
	return mounts, nil
}

// Ensure 仅由首次分卷调用；是否首次启动由本地生命周期检查点判断。
func (m *Manager) Ensure(ctx context.Context, s lifecycle.Spec) ([]Mount, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	if s.DesiredState != lifecycle.DesiredRunning {
		return m.Existing(s)
	}
	if err := PrivateDir(m.root); err != nil {
		return nil, err
	}
	unlock, err := control.WaitLock(ctx, filepath.Join(m.root, "volumes.lock"))
	if err != nil {
		return nil, err
	}
	defer unlock()
	records, err := m.loadRecords()
	if err != nil {
		return nil, err
	}
	return m.ensure(s, records)
}

// 旧非 root 实例首次独立升级可以将原 Runtime 目录转为受管目录，但不能分配新卷。
func (m *Manager) PrepareUpdate(ctx context.Context, s lifecycle.Spec) ([]Mount, error) {
	if s.SandboxRoot || s.SchemaVersion == lifecycle.SchemaV2 || s.RuntimePackage == nil {
		return m.Existing(s)
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	unlock, err := control.WaitLock(ctx, filepath.Join(m.root, "volumes.lock"))
	if err != nil {
		return nil, err
	}
	defer unlock()
	index, err := m.VolumeIndex()
	if err != nil {
		return nil, err
	}
	mounts, err := index.mounts(s)
	if err != nil {
		return nil, err
	}
	for i, v := range s.Volumes {
		r := index.records[v.ID]
		if v.Purpose != "runtime" || r.ManagedRuntime {
			continue
		}
		dir := mounts[i].Source
		if err := prepareRuntime(dir); err != nil {
			return nil, err
		}
		if err := prepareRuntimeState(dir, 1000); err != nil {
			return nil, err
		}
		r.ManagedRuntime = true
		index.records[v.ID] = r
		return mounts, m.saveRecords(index.records)
	}
	return mounts, nil
}

func (m *Manager) loadRecords() (map[string]Record, error) {
	registry := filepath.Join(m.root, "volumes.json")
	records := map[string]Record{}
	if info, err := os.Lstat(registry); err == nil {
		if !info.Mode().IsRegular() || info.Size() > 16<<20 {
			return nil, errors.New("卷映射类型或大小无效")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	raw, err := os.ReadFile(registry)
	if err == nil {
		if err = json.Unmarshal(raw, &records); err != nil || records == nil {
			return nil, errors.New("卷映射损坏，拒绝接管已有目录")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	} else {
		entries, e := os.ReadDir(filepath.Join(m.root, "volumes"))
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return nil, e
		}
		if len(entries) > 0 {
			return nil, errors.New("已有卷目录但映射丢失，拒绝接管已有目录")
		}
	}
	for id, r := range records {
		if id != r.Volume.ID || r.Environment == "" || r.Volume.Target() == "" || r.ManagedRuntime && r.Volume.Purpose != "runtime" {
			return nil, errors.New("卷映射不一致")
		}
	}
	return records, nil
}

func (m *Manager) saveRecords(records map[string]Record) error {
	b, err := json.Marshal(records)
	if err != nil {
		return err
	}
	if len(b) > 16<<20 {
		return errors.New("卷登记表超过安全读取上限，拒绝写入")
	}
	return control.Write(filepath.Join(m.root, "volumes.json"), b, 0600)
}

func (m *Manager) ensure(s lifecycle.Spec, records map[string]Record) ([]Mount, error) {
	if _, err := os.Lstat(collectionMarker(m.root, s.EnvironmentID)); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("持久卷正在回收或无法核实回收标记")
	}
	// 先核对所有绑定，避免部分修改后才发现其他卷属于别的环境。
	registered := 0
	for _, v := range s.Volumes {
		if r, ok := records[v.ID]; ok {
			registered++
			if r.Collecting {
				return nil, errors.New("持久卷正在回收，拒绝复用")
			}
			if r.Environment != s.EnvironmentID || r.Volume.Purpose != v.Purpose || r.SandboxRoot != s.SandboxRoot || r.SchemaVersion != s.SchemaVersion {
				return nil, errors.New("卷已被其他环境绑定或用途不同")
			}
			if r.Project != 0 {
				return nil, errors.New("此卷带有旧版项目配额；请先迁移到普通目录，数据保持不变")
			}
		}
	}
	// 一次登记整组卷，目录创建中断可以续建；登记残缺不能当作首次分配。
	if registered == 0 {
		for _, v := range s.Volumes {
			if _, err := os.Lstat(filepath.Join(m.root, "volumes", Key(v.ID))); !errors.Is(err, os.ErrNotExist) {
				return nil, errors.New("卷目录已存在但没有登记，或无法确认目录状态")
			}
			records[v.ID] = Record{Environment: s.EnvironmentID, Volume: v, SandboxRoot: s.SandboxRoot, SchemaVersion: s.SchemaVersion}
		}
		if err := m.saveRecords(records); err != nil {
			return nil, err
		}
	} else if registered != len(s.Volumes) {
		return nil, errors.New("持久卷登记不完整")
	}
	mounts := make([]Mount, 0, len(s.Volumes))
	for _, v := range s.Volumes {
		r := records[v.ID]
		dir := filepath.Join(m.root, "volumes", Key(v.ID))
		if err := PrivateDir(filepath.Dir(dir)); err != nil {
			return nil, err
		}
		if !r.Ready {
			if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return nil, err
			}
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("持久卷缺失或不是普通目录")
		}
		if !r.Ready {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil, err
			}
			if len(entries) != 0 {
				return nil, errors.New("未就绪卷目录不为空，拒绝接管已有数据")
			}
		}
		uid := 1000
		if s.SandboxRoot {
			uid = 0
		}
		if v.Purpose == "runtime" && (s.SandboxRoot || r.ManagedRuntime || s.RuntimePackage != nil) {
			if err := prepareRuntime(dir); err != nil {
				return nil, err
			}
			r.ManagedRuntime = true
		} else if !r.Ready || s.SchemaVersion != lifecycle.SchemaV2 {
			if v.Purpose == "home_tree" {
				err = prepareRuntime(dir)
			} else {
				err = prepare(dir, uid)
			}
			if err != nil {
				return nil, err
			}
		}
		r.Volume = v
		r.Ready = true
		records[v.ID] = r
		if err := m.saveRecords(records); err != nil {
			return nil, err
		}
		if r.ManagedRuntime {
			if err := prepareRuntimeState(dir, uid); err != nil {
				return nil, err
			}
		}
		mounts = append(mounts, Mount{dir, v.Target()})
	}
	return mounts, nil
}

func prepareRuntimeState(dir string, uid int) error {
	state := filepath.Join(dir, "state")
	if err := os.Mkdir(state, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(state)
	if err != nil || !info.IsDir() {
		return errors.New("runtime 状态目录不是普通目录")
	}
	if err := prepare(state, uid); err != nil {
		return err
	}
	return prepareRuntimeLock(filepath.Join(dir, "state.maintenance.lock"), uid)
}
