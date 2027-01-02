package driver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/dockerapi"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/runtimeupdate"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/standalone"
)

func (d *Driver) runtimeFiles(ctx context.Context, spec lifecycle.Spec) (standalone.Files, error) {
	if d.runtimeSource != nil {
		files, err := d.runtimeSource(ctx, spec)
		if err != nil {
			return standalone.Files{}, err
		}
		if files.Binary != "" {
			return files, nil
		}
	}
	return d.imageRuntime(ctx, spec)
}

func (d *Driver) imageRuntime(ctx context.Context, spec lifecycle.Spec) (standalone.Files, error) {
	if spec.SchemaVersion == lifecycle.SchemaV2 {
		return standalone.Files{}, errors.New("V2 规格缺少受管运行时")
	}
	image, err := d.image(ctx, spec)
	if err != nil {
		return standalone.Files{}, err
	}
	version := image.Config.Labels["com.chaitin.monkeyai.runtime.version"]
	if !lifecycle.ValidRuntimeVersion(version) {
		version = ""
	}
	return standalone.Files{Binary: standalone.Binary, Engine: standalone.Engine, Version: version}, nil
}
func (d *Driver) ensureManagedRuntime(ctx context.Context, spec lifecycle.Spec) error {
	if d.runtimeSource == nil {
		return errors.New("缺少独立运行时来源")
	}
	files, err := d.runtimeSource(ctx, spec)
	if err != nil {
		return &lifecycle.StartupError{Code: "runtime_verify_failed", Err: err}
	}
	if files.Binary != "" {
		if spec.RuntimePackage != nil && files.Version != spec.RuntimePackage.Version {
			return errors.New("运行时版本与目标不匹配")
		}
		return nil
	}
	if spec.RuntimePackage == nil || d.runtimeUpdater == nil {
		return errors.New("V2 规格缺少独立运行时发行资源")
	}
	if err := d.runtimeUpdater(ctx, spec); err != nil {
		return &lifecycle.StartupError{Code: "runtime_prepare_failed", Err: err}
	}
	files, err = d.runtimeFiles(ctx, spec)
	if err != nil {
		return err
	}
	if files.Version != spec.RuntimePackage.Version {
		return errors.New("运行时版本与目标不匹配")
	}
	return nil
}

func (d *Driver) UpdateRuntime(ctx context.Context, spec lifecycle.Spec) error {
	if spec.DesiredState != lifecycle.DesiredStopped || spec.RuntimePackage == nil || !spec.PersistentContainer || d.runtimeUpdater == nil {
		return errors.New("runtime 更新需要已停止的持久容器")
	}
	container, err := d.load(ctx, spec, "")
	if spec.SchemaVersion == lifecycle.SchemaV2 && container.ID == "" && dockerapi.NotFound(err) {
		if err := d.verifyPreparation(spec); err != nil {
			return err
		}
		return d.runtimeUpdater(ctx, spec)
	}
	if err != nil {
		return err
	}
	if container.State.Running || container.State.Paused || container.State.Dead || container.State.Status != "created" && container.State.Status != "exited" {
		return errors.New("容器未确认停止，拒绝更新 runtime")
	}
	return d.runtimeUpdater(ctx, spec)
}

// 首次准备 Runtime 先于创建主容器。只允许修复从未绑定容器且卷登记完整的停止目标。
func (d *Driver) verifyPreparation(spec lifecycle.Spec) error {
	state, err := (lifecycle.FileStore{Root: filepath.Join(filepath.Dir(d.root), "states")}).Load(spec.EnvironmentID)
	if err != nil {
		return err
	}
	if state.Phase != lifecycle.PhaseStopped || state.ProviderRef != "" || !reflect.DeepEqual(state.Spec, spec) {
		return errors.New("未确认该环境停在首次创建前")
	}
	if _, err := os.Lstat(filepath.Join(d.root, "retired", instanceKey(spec))); !errors.Is(err, os.ErrNotExist) {
		return errors.New("实例已回收或无法核实回收记录")
	}
	raw, err := os.ReadFile(filepath.Join(d.instanceDir(spec), "spec.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && string(raw) != fingerprint(spec) {
		return errors.New("实例控制目录归属不一致")
	}
	_, err = d.volumes.Existing(spec)
	return err
}

func (d *Driver) RuntimeVersion(ctx context.Context, spec lifecycle.Spec) (string, error) {
	mounts, err := d.volumes.Existing(spec)
	if err != nil {
		return "", err
	}
	for _, m := range mounts {
		if m.Target == "/var/lib/monkeyai" {
			files, err := runtimeupdate.New(m.Source, nil).Inspect()
			if err != nil || files.Binary != "" {
				return files.Version, err
			}
			break
		}
	}
	files, err := d.imageRuntime(ctx, spec)
	return files.Version, err
}
