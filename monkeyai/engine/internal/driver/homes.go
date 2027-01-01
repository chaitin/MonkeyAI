package driver

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/dockerapi"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/initbin"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/storage"
)

const probeOwner = "image-check"

func (d *Driver) cleanupProbes(ctx context.Context, s lifecycle.Spec, image string) error {
	if s.SchemaVersion != lifecycle.SchemaV2 {
		return nil
	}
	filter, _ := json.Marshal(map[string][]string{"label": {ownerLabel + "=" + probeOwner, "io.monkeyai.environment=" + s.EnvironmentID}})
	var matches []struct {
		ID string `json:"Id"`
	}
	if err := d.client.Do(ctx, "GET", "/containers/json?all=true&filters="+url.QueryEscape(string(filter)), nil, &matches); err != nil {
		return err
	}
	for _, m := range matches {
		if err := d.probe(ctx, s, m.ID, image, true); err != nil {
			return err
		}
	}
	return nil
}

// 过滤标签只用于缩小查询范围。清理前按完整 ID 核对归属、状态和隔离条件，绝不强删。
func (d *Driver) probe(ctx context.Context, s lifecycle.Spec, id, image string, remove bool) error {
	if s.SchemaVersion != lifecycle.SchemaV2 || len(id) != 64 || strings.Trim(id, "0123456789abcdef") != "" {
		return errors.New("无法核对镜像检查容器标识")
	}
	base := "/containers/" + id
	var c container
	if err := d.client.Do(ctx, "GET", base+"/json", nil, &c); err != nil {
		if dockerapi.NotFound(err) {
			return nil
		}
		return err
	}
	h, l := c.HostConfig, c.Config.Labels
	if c.ID != id || l[ownerLabel] != probeOwner || l["io.monkeyai.environment"] != s.EnvironmentID {
		return errors.New("镜像检查容器归属不符")
	}
	if c.State.Status != "created" || c.State.Running || c.State.Paused || c.State.Restarting || c.State.Dead ||
		len(c.Mounts)+len(h.Binds)+len(h.Mounts)+len(h.VolumesFrom)+len(h.Tmpfs) > 0 ||
		h.NetworkMode != "none" || h.Runtime != dockerapi.Runtime || h.Privileged || !h.ReadonlyRootfs ||
		len(h.CapAdd) > 0 || !slices.Equal(h.CapDrop, []string{"ALL"}) || !slices.Equal(h.SecurityOpt, []string{"no-new-privileges:true"}) {
		return errors.New("镜像检查容器状态或隔离配置不符，拒绝清理")
	}
	if !slices.Equal(c.Config.Entrypoint, []string{initbin.Target}) || len(c.Config.Cmd) != 0 || c.Config.WorkingDir != "/" ||
		c.Config.Image != c.Image || c.Image == "" || image != "" && c.Image != image {
		return errors.New("镜像检查容器的入口或镜像不符")
	}
	if l["io.monkeyai.instance"] == "" && l[fingerprintLabel] == "" {
		// 旧探针没有实例标签。必须匹配本地实例凭据以及已核验的镜像。
		marker := filepath.Join(d.instanceDir(s), "spec.json")
		if s.DesiredState == lifecycle.DesiredDeleted {
			if _, err := os.Lstat(marker); os.IsNotExist(err) {
				marker = filepath.Join(d.root, "retired", instanceKey(s))
			}
		}
		raw, err := os.ReadFile(marker)
		if err != nil || string(raw) != fingerprint(s) {
			return errors.New("旧镜像检查容器缺少匹配的实例记录")
		}
		if image == "" {
			var local imageInfo
			if err := d.client.Do(ctx, "GET", "/images/"+dockerapi.Escape(c.Image)+"/json", nil, &local); err != nil {
				return err
			}
			if local.ID != c.Image || !slices.ContainsFunc(local.RepoDigests, func(ref string) bool { return strings.HasSuffix(ref, "@"+s.ImageDigest) }) {
				return errors.New("无法确认旧镜像检查容器的镜像归属")
			}
		}
	} else if c.Name != "/"+instanceKey(s)+"-check" || l["io.monkeyai.instance"] != s.InstanceID || l[fingerprintLabel] != fingerprint(s) {
		return errors.New("镜像检查容器实例归属不符")
	}
	if remove {
		if err := d.client.Do(ctx, "DELETE", base+"?force=false&v=false", nil, nil); err != nil && !dockerapi.NotFound(err) {
			return err
		}
	}
	return nil
}

// 只读未启动容器的合并文件系统，既不运行镜像程序，也不挂载用户卷。
func (d *Driver) seedHomes(ctx context.Context, s lifecycle.Spec, image string, mounts []storage.Mount) (result error) {
	if err := d.cleanupProbes(ctx, s, image); err != nil {
		return err
	}
	dir := d.instanceDir(s)
	marker := filepath.Join(dir, "homes.ready")
	if raw, err := os.ReadFile(marker); err == nil {
		if string(raw) != fingerprint(s) {
			return errors.New("用户卷初始化标识不一致")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var created struct{ ID string }
	probe := createBody{Config: Config{Image: image, Entrypoint: []string{initbin.Target}, Cmd: []string{}, WorkingDir: "/", Labels: labels(s)}, HostConfig: HostConfig{NetworkMode: "none", Runtime: dockerapi.Runtime, ReadonlyRootfs: true, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges:true"}}}
	probe.Labels[ownerLabel] = probeOwner
	if err := d.client.Do(ctx, "POST", "/containers/create?name="+instanceKey(s)+"-check", probe, &created); err != nil {
		return err
	}
	if created.ID == "" {
		return errors.New("镜像检查容器缺少标识")
	}
	base := "/containers/" + dockerapi.Escape(created.ID)
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if err := d.client.Do(cleanup, "DELETE", base+"?force=false&v=false", nil, nil); err != nil && !dockerapi.NotFound(err) {
			result = errors.Join(result, err)
		}
	}()
	for _, parent := range []string{"/opt", "/opt/monkeyai", "/opt/monkeyai/bin", initbin.Target, "/var", "/var/lib", "/var/lib/monkeyai", "/workspace"} {
		body, err := d.client.Stream(ctx, "GET", base+"/archive?path="+url.QueryEscape(parent), nil)
		if dockerapi.NotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		entry, err := tar.NewReader(io.LimitReader(body, 1<<20)).Next()
		body.Close()
		if err != nil || parent == initbin.Target || entry.Typeflag != tar.TypeDir {
			return &lifecycle.StartupError{Code: "home_init_conflict", Err: fmt.Errorf("镜像平台挂载点冲突：%s", parent)}
		}
	}
	for _, m := range mounts {
		if m.Target != "/root" && m.Target != "/home" {
			continue
		}
		if err := d.seedHome(ctx, base, dir, m); err != nil {
			return &lifecycle.StartupError{Code: "home_init_conflict", Err: fmt.Errorf("%s: %w", m.Target, err)}
		}
	}
	return control.Write(marker, []byte(fingerprint(s)), 0600)
}

func (d *Driver) seedHome(ctx context.Context, base, dir string, m storage.Mount) error {
	// 每个卷单独记录提交进度；目录替换前先写意图，崩溃后只补齐未完成的重命名。
	stage := m.Source + ".seed"
	intent := filepath.Join(dir, filepath.Base(m.Target)+".seed")
	if _, err := os.Lstat(intent); err == nil {
		if _, err = os.Lstat(stage); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		return commitHome(stage, m.Source)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries, err := os.ReadDir(m.Source)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return errors.New("新卷已有内容")
	}
	body, err := d.client.Stream(ctx, "GET", base+"/archive?path="+url.QueryEscape(m.Target), nil)
	if dockerapi.NotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer body.Close()
	if err = os.RemoveAll(stage); err != nil {
		return err
	}
	if err = os.Mkdir(stage, 0700); err != nil {
		return err
	}
	defer func() {
		if _, e := os.Lstat(intent); errors.Is(e, os.ErrNotExist) {
			_ = os.RemoveAll(stage)
		}
	}()
	if err = seedArchive(body, m.Target, stage); err != nil {
		return err
	}
	if m.Target == "/home" {
		if err = os.Chmod(stage, 0755); err != nil {
			return err
		}
	}
	if err = control.Write(intent, []byte(m.Target), 0600); err != nil {
		return err
	}
	return commitHome(stage, m.Source)
}

func commitHome(stage, dest string) error {
	for _, dir := range []string{stage, dest} {
		st, err := os.Lstat(dir)
		if err != nil || !st.IsDir() {
			return errors.New("用户卷暂存或目标目录无效")
		}
	}
	// POSIX rename 可原子替换空目录，目标有数据时拒绝覆盖。
	if err := syscall.Rename(stage, dest); err != nil {
		return err
	}
	parent, err := os.Open(filepath.Dir(dest))
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Sync()
}

func seedArchive(reader io.Reader, target, stage string) error {
	limited := &io.LimitedReader{R: reader, N: 16 << 20}
	input := tar.NewReader(limited)
	root := path.Base(target)
	for n := 0; n < 4096; n++ {
		h, err := input.Next()
		if err == io.EOF && n > 0 {
			if limited.N == 0 {
				return errors.New("镜像用户目录超过初始化上限")
			}
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(h.Name, "/")
		if n == 0 {
			if h.Typeflag != tar.TypeDir || name != root {
				return errors.New("挂载目标不是普通目录")
			}
			continue
		}
		rel, ok := strings.CutPrefix(name, root+"/")
		if !ok || !filepath.IsLocal(rel) || rel == "." || path.Clean(rel) != rel || h.Uid < 0 || h.Gid < 0 || h.Uid > 1<<31-1 || h.Gid > 1<<31-1 {
			return errors.New("镜像用户目录路径或属主无效")
		}
		parts := strings.Split(rel, "/")
		dst := filepath.Join(stage, rel)
		switch {
		case target == "/home" && len(parts) == 1 && h.Typeflag == tar.TypeDir:
			if err = os.Mkdir(dst, 0700); err != nil {
				return err
			}
		case h.Typeflag == tar.TypeReg && h.Size <= 1<<20 && (target == "/root" && len(parts) == 1 || target == "/home" && len(parts) == 2):
			switch path.Base(rel) {
			case ".bashrc", ".bash_logout", ".profile", ".zshrc":
			default:
				return errors.New("存在非白名单文件，请检查镜像用户目录")
			}
			f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				return err
			}
			_, err = io.CopyN(f, input, h.Size)
			if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
				return err
			}
		default:
			return errors.New("存在非白名单目录、链接或特殊文件")
		}
		if err = os.Chown(dst, h.Uid, h.Gid); err != nil {
			return err
		}
		if err = os.Chmod(dst, os.FileMode(h.Mode)&0777); err != nil {
			return err
		}
	}
	return errors.New("用户目录条目过多")
}
