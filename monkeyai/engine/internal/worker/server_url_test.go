package worker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

func TestHostTargetUsesServerURLOnlyForCurrentServer(t *testing.T) {
	original := target(t)
	original.NetworkPolicy = "public-only"
	original.Image = "control.example/environments/image@" + original.ImageDigest
	original.Runtime = &lifecycle.Runtime{Server: "https://control.example", ServerID: "server-a", UserID: "user-a"}
	cfg := control.Config{Server: "https://control.example"}
	unchanged, err := hostTarget(original, cfg)
	if err != nil || !reflect.DeepEqual(unchanged, original) {
		t.Fatal("默认地址改变了环境规格", err)
	}
	cfg.ServerURL = "http://127.0.0.1:8080/"
	got, err := hostTarget(original, cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := original
	want.Image = "127.0.0.1:8080/environments/image@" + original.ImageDigest
	want.Runtime = &lifecycle.Runtime{Server: "http://127.0.0.1:8080", ServerID: "server-a", UserID: "user-a"}
	if !reflect.DeepEqual(got, want) || original.Runtime.Server != cfg.Server {
		t.Fatal("未保持环境身份、镜像摘要或原始规格", got)
	}
	cfg.ServerURL = "https://Engine.Corp.Example:8443"
	got, err = hostTarget(original, cfg)
	if err != nil || got.Image != "engine.corp.example:8443/environments/image@"+original.ImageDigest || got.Runtime.Server != cfg.ServerURL || original.Runtime.Server != cfg.Server {
		t.Fatal("大写入口不应改变签名身份或阻断规格同步", got.Image, err)
	}
	original.Image = "registry.example/environments/image@" + original.ImageDigest
	original.Runtime = &lifecycle.Runtime{Server: "https://other.example", ServerID: "other", UserID: "user-a"}
	got, err = hostTarget(original, cfg)
	if err != nil || !reflect.DeepEqual(got, original) {
		t.Fatal("改写了其他服务的地址", got, err)
	}
}
func TestServerSwitchPinsExistingInstance(t *testing.T) {
	s := target(t)
	s.NetworkPolicy = "public-only"
	s.Image = "control.example/environments/test@" + s.ImageDigest
	s.Runtime = &lifecycle.Runtime{Server: "https://control.example", UserID: "user-a", ServerID: "server-a"}
	cfg := control.Config{Server: s.Runtime.Server, ServerURL: "http://10.20.30.40:8080", PreviousURLs: []string{s.Runtime.Server}}
	newSpec, err := hostTarget(s, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if newSpec.Image == s.Image || newSpec.Runtime.Server != cfg.ServerURL {
		t.Fatal("新实例未用内网入口")
	}
	before := newSpec
	if err = pinAccess(&newSpec, s, cfg); err != nil || !reflect.DeepEqual(newSpec, s) {
		t.Fatal("改址改变原实例指纹", newSpec, err)
	}
	old := s
	old.InstanceID = "another"
	if err = pinAccess(&before, old, cfg); err != nil || before.Runtime.Server != cfg.ServerURL {
		t.Fatal("新实例错误沿用旧入口", before, err)
	}
	before.Runtime.UserID = "someone-else"
	if err = pinAccess(&before, s, cfg); err != nil || before.Runtime.UserID == s.Runtime.UserID {
		t.Fatal("掩盖了身份变化", before, err)
	}
}
func TestSwitchGateKeepsActiveJob(t *testing.T) {
	s := target(t)
	remote, client := server(t, s)
	executor := &fakeExecutor{block: true, began: make(chan struct{}, 1), cancelled: make(chan struct{}, 1)}
	root := filepath.Join(directory(t), "commands")
	w, err := New(root, executor)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	tick := func() {
		t.Helper()
		if err := w.Tick(t.Context(), client, control.Config{HostID: "host-test"}); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	wait(t, func() bool { return len(executor.began) == 1 })
	pause, err := control.Lock(root + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	if release, err := control.Lock(root + ".active.lock"); err == nil {
		release()
		pause()
		t.Fatal("运行中任务未被排空检查识别")
	}
	remote.mu.Lock()
	remote.target.Generation++
	remote.target.DesiredState = lifecycle.DesiredStopped
	remote.mu.Unlock()
	tick()
	pause()
	if len(executor.cancelled) != 0 || w.snapshot(s.EnvironmentID)[0].Generation != s.Generation {
		t.Fatal("暂停期间接受了新代次或取消了原任务")
	}
	tick()
	wait(t, func() bool { return len(executor.cancelled) == 1 })
	w.wg.Wait()
	release, err := control.Lock(root + ".active.lock")
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestSwitchAcceptsStableEnvironments(t *testing.T) {
	root := directory(t)
	dir := filepath.Join(root, "commands")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if id, err := SwitchReady(root); err != nil || id.ServerID != "" || len(id.Running) != 0 {
		t.Fatal(id, err)
	}
	s := target(t)
	s.NetworkPolicy = "public-only"
	s.Runtime = &lifecycle.Runtime{Server: "https://control.example", UserID: "user-a", ServerID: "server-a"}
	s.DesiredState = lifecycle.DesiredStopped
	job := entry{Target: s, Result: &Observation{EnvironmentID: s.EnvironmentID, InstanceID: s.InstanceID, Generation: s.Generation, Phase: "stopped"}}
	file := filepath.Join(dir, s.EnvironmentID+".json")
	write := func() {
		raw, _ := json.Marshal(job)
		if err := os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	store := lifecycle.FileStore{Root: filepath.Join(root, "environments", "states")}
	if err := store.Save(s.EnvironmentID, lifecycle.State{Spec: s, Phase: lifecycle.PhaseStopped}); err != nil {
		t.Fatal(err)
	}
	write()
	if _, err := SwitchReady(root); err == nil {
		t.Fatal("尚未确认停止")
	}
	job.Acknowledged = true
	write()
	if id, err := SwitchReady(root); err != nil || id.ServerID != "server-a" || len(id.Running) != 0 {
		t.Fatal(id, err)
	}
	job.Target.DesiredState = lifecycle.DesiredRunning
	job.Result.Phase = "running"
	write()
	if _, err := SwitchReady(root); err == nil {
		t.Fatal("接受了命令与实例状态不一致的记录")
	}
	if err := store.Save(s.EnvironmentID, lifecycle.State{Spec: job.Target, Phase: lifecycle.PhaseRunning}); err != nil {
		t.Fatal(err)
	}
	job.Acknowledged = false // 周期巡检结果仍在等待后台接收。
	write()
	if snapshot, err := SwitchReady(root); err != nil || snapshot.ServerID != "server-a" || len(snapshot.Running) != 1 || snapshot.Running[0] != control.RouteKey(s.EnvironmentID, s.InstanceID, s.Generation) {
		t.Fatal(snapshot, err)
	}
	job.Result = nil
	write()
	if _, err := SwitchReady(root); err == nil {
		t.Fatal("接受了正在启动的实例")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchReady(root); err == nil {
		t.Fatal("命令记录丢失")
	}
}
